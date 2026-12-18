package gateway

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// releaseServer is a fake GitHub on loopback, with a certificate for the
// release hosts and one off-list host, reached through the gateway's own
// resolver and dialer seams. It records each request's User-Agent and
// headers.
type releaseServer struct {
	srv     *httptest.Server
	roots   *x509.CertPool
	mu      sync.Mutex
	headers []http.Header
}

func newReleaseServer(t *testing.T) *releaseServer {
	t.Helper()
	rs := &releaseServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "release body") })
	mux.HandleFunc("/to-assets", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://release-assets.githubusercontent.com/ok?sig=secret", http.StatusFound)
	})
	mux.HandleFunc("/off-list", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://evil.example/ok", http.StatusFound)
	})
	mux.HandleFunc("/to-http", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://release-assets.githubusercontent.com/ok", http.StatusFound)
	})
	mux.HandleFunc("/missing", http.NotFound)
	mux.HandleFunc("/big", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, 101)) })
	mux.HandleFunc("/big-unannounced", func(w http.ResponseWriter, _ *http.Request) {
		w.(http.Flusher).Flush() // chunked: no Content-Length to refuse early
		_, _ = w.Write(make([]byte, 101))
	})
	mux.HandleFunc("/truncated", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "90")
		_, _ = w.Write(make([]byte, 10))
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = buf.Flush()
			_ = conn.Close()
		}
	})
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rs.mu.Lock()
		rs.headers = append(rs.headers, r.Header.Clone())
		rs.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	cert, roots := releaseCert(t)
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	rs.srv, rs.roots = srv, roots
	return rs
}

func releaseCert(t *testing.T) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		DNSNames:    append(append([]string(nil), releaseHosts...), "evil.example"),
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature,
		IsCA: true, BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}, roots
}

func (rs *releaseServer) client(t *testing.T) *ReleaseClient {
	t.Helper()
	answers := map[string][]string{"evil.example": {"203.0.113.9"}}
	for _, h := range releaseHosts {
		answers[h] = []string{"140.82.112.5"}
	}
	d := &recordingDial{target: rs.srv.Listener.Addr().String()}
	c, err := newReleaseClient(Options{resolver: newResolver(answers), dial: d.dial, rootCAs: rs.roots})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func readLogLines(t *testing.T, dir string) []map[string]any {
	t.Helper()
	f, err := os.Open(filepath.Join(dir, egressLogName))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []map[string]any
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("log line %q: %v", sc.Text(), err)
		}
		lines = append(lines, m)
	}
	return lines
}

// TestFetchRelease drives creep update's only network path through the
// gateway's resolver and dialer seams against a fake GitHub: what is
// refused before anything is logged or sent, what fails after the request
// line, and what egress.log records (ADR 0047, threat model U1, U4).
func TestFetchRelease(t *testing.T) {
	rs := newReleaseServer(t)
	tests := []struct {
		name      string
		url       string
		want      string
		wantErr   error
		logged    bool   // a fetch line was written
		outcome   string // its result line
		finalHost string
	}{
		{"ok", "https://api.github.com/ok", "release body", nil, true, OutcomeResponse, "api.github.com"},
		{"redirect to the asset host", "https://github.com/to-assets", "release body", nil, true, OutcomeResponse, "release-assets.githubusercontent.com"},
		{"redirect off the allowlist", "https://github.com/off-list", "", ErrRedirect, true, OutcomeRedirect, ""},
		{"redirect to plain http", "https://github.com/to-http", "", ErrRedirect, true, OutcomeRedirect, ""},
		{"error status", "https://github.com/missing", "", ErrReleaseStatus, true, OutcomeStatus, "github.com"},
		{"oversized, announced", "https://github.com/big", "", ErrResponseTooLarge, true, OutcomeTooLarge, "github.com"},
		{"oversized, chunked", "https://github.com/big-unannounced", "", ErrResponseTooLarge, true, OutcomeTooLarge, "github.com"},
		{"truncated download", "https://github.com/truncated", "", io.ErrUnexpectedEOF, true, OutcomeTransport, "github.com"},
		{"host off the allowlist", "https://evil.example/ok", "", ErrReleaseURL, false, "", ""},
		{"plain http", "http://github.com/ok", "", ErrReleaseURL, false, "", ""},
		{"credentials in the URL", "https://user:pw@github.com/ok", "", ErrReleaseURL, false, "", ""},
		{"another port", "https://github.com:8443/ok", "", ErrReleaseURL, false, "", ""},
		{"relative URL", "/ok", "", ErrReleaseURL, false, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			l, err := OpenReleaseLog(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			body, err := l.FetchRelease(context.Background(), rs.client(t), tt.url, "update", 100)
			if tt.wantErr == nil && (err != nil || string(body) != tt.want) {
				t.Fatalf("FetchRelease = %q, %v; want %q", body, err, tt.want)
			}
			if tt.wantErr != nil && (!errors.Is(err, tt.wantErr) || body != nil) {
				t.Fatalf("FetchRelease = %q, %v; want %v", body, err, tt.wantErr)
			}
			if !tt.logged && !errors.Is(err, ErrNotSent) {
				t.Fatalf("refused URL error %v does not carry ErrNotSent", err)
			}
			checkFetchLog(t, readLogLines(t, dir), tt.logged, tt.outcome, tt.finalHost)
		})
	}
}

func checkFetchLog(t *testing.T, lines []map[string]any, logged bool, outcome, host string) {
	t.Helper()
	if !logged {
		if len(lines) != 0 {
			t.Fatalf("refused URL logged: %v", lines)
		}
		return
	}
	if len(lines) != 2 || lines[0]["type"] != "fetch" || lines[1]["type"] != "fetch_result" || lines[0]["id"] != lines[1]["id"] {
		t.Fatalf("log = %v, want one fetch and its fetch_result", lines)
	}
	if strings.ContainsAny(lines[0]["url"].(string), "?@") {
		t.Fatalf("logged URL %q keeps a query or credentials", lines[0]["url"])
	}
	if lines[1]["outcome"] != outcome || (host != "" && lines[1]["host"] != host) {
		t.Fatalf("result line = %v, want outcome %s from %s", lines[1], outcome, host)
	}
}

// TestFetchReleaseSendsNothingAboutTheUser checks every request carries
// only the fixed User-Agent and no credential or identifying header, even
// when the environment holds a GitHub token (threat model U4).
func TestFetchReleaseSendsNothingAboutTheUser(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "ghp_notsentnotsentnotsentnotsentnotsent")
	rs := newReleaseServer(t)
	l, err := OpenReleaseLog(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err := l.FetchRelease(context.Background(), rs.client(t), "https://github.com/to-assets", "update", 100); err != nil {
		t.Fatal(err)
	}
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if len(rs.headers) != 2 {
		t.Fatalf("requests = %d, want the redirect and the asset", len(rs.headers))
	}
	for _, h := range rs.headers {
		for name := range h {
			switch name {
			case "User-Agent", "Accept-Encoding":
			default:
				t.Errorf("request carried header %s", name)
			}
		}
		if h.Get("User-Agent") != releaseUserAgent {
			t.Errorf("User-Agent = %q", h.Get("User-Agent"))
		}
	}
}

// TestReleaseHostsArePinned keeps the release allowlist to GitHub's hosts.
func TestReleaseHostsArePinned(t *testing.T) {
	want := "api.github.com github.com release-assets.githubusercontent.com objects.githubusercontent.com"
	if got := strings.Join(releaseHosts, " "); got != want {
		t.Fatalf("releaseHosts = %s, want %s", got, want)
	}
}
