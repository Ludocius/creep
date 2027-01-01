package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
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
