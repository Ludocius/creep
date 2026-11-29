package gateway

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

// #355: only a timeout after the whole request was written is ErrNoReply,
// which calibration may read as a slow model. A dial or TLS handshake
// timeout (no connection, nothing sent) and a non-timeout failure after
// the write stay what they were.
func TestNoReplyOnlyAfterTheRequest(t *testing.T) {
	// Bounded, so Close never waits on a connection the client dropped.
	silent := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	t.Cleanup(silent.Close)
	dropping := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	}))
	t.Cleanup(dropping.Close)
	mute := muteListener(t)

	short := 100 * time.Millisecond
	dialTimeout := func(context.Context, string, string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded}
	}
	tests := []struct {
		name      string
		transport *http.Transport
		url       string
		noReply   bool
		timeout   bool
	}{
		{"no reply headers in time", &http.Transport{ResponseHeaderTimeout: short}, silent.URL, true, true},
		{"dial timeout", &http.Transport{DialContext: dialTimeout}, silent.URL, false, true},
		{"TLS handshake timeout", &http.Transport{TLSHandshakeTimeout: short}, "https://" + mute, false, true},
		{"connection dropped after the request", &http.Transport{}, dropping.URL, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &http.Client{Transport: tt.transport, Timeout: 10 * time.Second}
			t.Cleanup(tt.transport.CloseIdleConnections)
			_, _, err := post(context.Background(), client, Call{Endpoint: tt.url, Payload: []byte("{}")})
			if err == nil {
				t.Fatal("post succeeded")
			}
			if got := errors.Is(err, ErrNoReply); got != tt.noReply {
				t.Errorf("err = %v: ErrNoReply %t, want %t", err, got, tt.noReply)
			}
			var to interface{ Timeout() bool }
			if got := errors.As(err, &to) && to.Timeout(); got != tt.timeout {
				t.Errorf("err = %v: timeout %t, want %t", err, got, tt.timeout)
			}
		})
	}
}

// muteListener accepts TCP connections and never writes, so a TLS client
// waits for a ServerHello that never comes.
func muteListener(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	t.Cleanup(func() {
		close(done)
		_ = ln.Close()
	})
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				<-done
				_ = conn.Close()
			}()
		}
	}()
	return ln.Addr().String()
}
