package gateway

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
)

// fixedResolver answers every name with one address.
type fixedResolver struct{ ip string }

func (r fixedResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr(r.ip)}, nil
}

// Protection (#825): only a failure that may pass is worth a second send
// of the payload. The errors are what post returns through the production
// client, so a wrapper that hides the cause fails here.
func TestTransientExchange(t *testing.T) {
	cut := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte("{"))
	}))
	t.Cleanup(cut.Close)
	dropping := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if conn, _, err := w.(http.Hijacker).Hijack(); err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(dropping.Close)
	// An HTTP/2 stream reset after the headers, as the production client,
	// which speaks HTTP/2, sees a cut reply (#832 review A4).
	reset := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 2 {
			t.Errorf("the client spoke %s, want HTTP/2", r.Proto)
		}
		_, _ = w.Write([]byte("{"))
		_ = http.NewResponseController(w).Flush()
		panic(http.ErrAbortHandler)
	}))
	reset.EnableHTTP2 = true
	reset.StartTLS()
	t.Cleanup(reset.Close)
	trusted := x509.NewCertPool()
	trusted.AddCert(reset.Certificate())
	moved := httptest.NewServer(http.RedirectHandler("/elsewhere", http.StatusTemporaryRedirect))
	t.Cleanup(moved.Close)
	selfSigned := httptest.NewTLSServer(http.NotFoundHandler())
	t.Cleanup(selfSigned.Close)
	down := httptest.NewServer(http.NotFoundHandler())
	down.Close()

	host := func(raw string) string { return strings.SplitN(raw, "://", 2)[1] }
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	tests := []struct {
		name string
		ctx  context.Context
		opts Options
		url  string
		want bool
	}{
		{"connection refused", nil, Options{Allow: []string{host(down.URL)}}, down.URL, true},
		{"connection dropped", nil, Options{Allow: []string{host(dropping.URL)}}, dropping.URL, true},
		{"body cut", nil, Options{Allow: []string{host(cut.URL)}}, cut.URL, true},
		{"HTTP/2 stream reset", nil, Options{Allow: []string{host(reset.URL)}, rootCAs: trusted}, reset.URL + "/v1?key=ZZSECRET", true},
		{"canceled", canceled, Options{Allow: []string{host(dropping.URL)}}, dropping.URL, false},
		{"redirect", nil, Options{Allow: []string{host(moved.URL)}}, moved.URL, false},
		{"host not allowed", nil, Options{Allow: []string{"models.example.com"}}, dropping.URL, false},
		{"plain http", nil, Options{Allow: []string{"models.example.com"}}, "http://models.example.com", false},
		{"private address", nil, Options{Allow: []string{"models.example.com"}, resolver: fixedResolver{"10.0.0.1"}}, "https://models.example.com", false},
		{"certificate not trusted", nil, Options{Allow: []string{host(selfSigned.URL)}}, selfSigned.URL, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hc, err := newHTTPClient(tt.opts)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(hc.CloseIdleConnections)
			ctx := tt.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			_, _, err = post(ctx, withoutRedirects(hc), Call{Endpoint: tt.url, Payload: []byte("{}")})
			if err == nil {
				t.Fatal("post succeeded")
			}
			if strings.Contains(err.Error(), "ZZSECRET") {
				t.Errorf("the error quotes the URL's key: %v", err)
			}
			if got := Transient(fmt.Errorf("gateway call x: %w", err)); got != tt.want {
				t.Errorf("Transient(%v) = %v, want %v", err, got, tt.want)
			}
		})
	}
}

// Every refusal and every error Transient does not know is permanent, also
// next to a transient one: a doubt never sends the code again.
func TestTransientCommandAndRefusals(t *testing.T) {
	exit := &CommandExitError{Code: 1}
	full := &fs.PathError{Op: "write", Path: "egress.log", Err: syscall.ENOSPC}
	refused := &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"exit status", exit, true},
		{"killed or not started", &CommandExitError{Code: -1}, true},
		{"command timeout", ErrCommandTimeout, true},
		{"no reply", fmt.Errorf("%w: late", ErrNoReply), true},
		{"body stalled", ErrResponseStalled, true},
		{"nil", nil, false},
		{"unknown", errors.New("disk full"), false},
		{"consent", notSent(&ConsentError{Endpoint: "x", Err: ErrNoConsent}), false},
		{"budget", notSent(&BudgetError{Limit: LimitRunCalls}), false},
		{"budget after an exit", errors.Join(notSent(&BudgetError{}), exit), false},
		{"wait for a slot timed out", notSent(&url.Error{Op: "Post", Err: context.DeadlineExceeded}), false},
		{"refused connection", fmt.Errorf("dial pinned addresses: %w", errors.Join(refused)), true},
		{"reset connection", &url.Error{Op: "Post", Err: &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET}}, true},
		{"disk full", fmt.Errorf("egress log: write: %w", full), false},
		{"exit, then disk full", errors.Join(exit, fmt.Errorf("egress log: write: %w", full)), false},
		{"refused connection, then disk full", errors.Join(refused, full), false},
		{"link error", errors.Join(exit, &os.LinkError{Op: "rename", Err: syscall.EIO}), false},
		{"system call on a file", errors.Join(exit, os.NewSyscallError("fsync", syscall.EIO)), false},
		{"bare errno", fmt.Errorf("sync: %w", syscall.EIO), false},
		{"exit, then bare errno", errors.Join(exit, syscall.EIO), false},
		{"exit, then short write", errors.Join(exit, io.ErrShortWrite), false},
		{"tool use", &ToolUseError{Created: []string{"x"}}, false},
		{"reply too large", ErrResponseTooLarge, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Transient(tt.err); got != tt.want {
				t.Errorf("Transient(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// Protection (#832 review A1): a call that was sent, whose result line
// egress.log could not take, is never sent again, whether or not the
// exchange itself failed in a way that may pass.
func TestUnloggedResultIsNotTransient(t *testing.T) {
	for _, drop := range []bool{false, true} {
		t.Run(fmt.Sprintf("connection dropped %v", drop), func(t *testing.T) {
			var log *EgressLog
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = log.f.Close() // the request line is in; the result line cannot be
				if conn, _, err := w.(http.Hijacker).Hijack(); drop && err == nil {
					_ = conn.Close()
				} else if err == nil {
					_, _ = io.WriteString(conn, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\n{}")
					_ = conn.Close()
				}
			}))
			t.Cleanup(srv.Close)
			var err error
			log, err = OpenEgressLog(runDir(t), allowAllConsent(t), roomyBudget(t))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = log.Close() })
			client, err := NewClient(Options{Allow: []string{strings.TrimPrefix(srv.URL, "http://")}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(client.CloseIdleConnections)
			_, err = log.Send(context.Background(), client, Call{Endpoint: srv.URL, Model: "m", Purpose: "reader", Payload: []byte("{}"), ReserveTokens: 1})
			if !errors.Is(err, os.ErrClosed) || !errors.Is(err, ErrEgressLog) || errors.Is(err, ErrNotSent) {
				t.Fatalf("err = %v, want a sent call whose result line failed", err)
			}
			if Transient(err) {
				t.Errorf("Transient(%v) = true", err)
			}
		})
	}
}
