package gateway

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptrace"
	"sync/atomic"
)

// ErrNoReply means the endpoint took the whole request and sent no reply
// headers in time: the model is slow, not unreachable. A DNS, dial or TLS
// timeout never carries it, since no request was written (#355).
var ErrNoReply = errors.New("model endpoint sent no reply in time")

// replyTrace returns ctx with a trace that records whether the request
// was written in full.
func replyTrace(ctx context.Context) (context.Context, *atomic.Bool) {
	wrote := &atomic.Bool{}
	trace := &httptrace.ClientTrace{WroteRequest: func(i httptrace.WroteRequestInfo) {
		if i.Err == nil {
			wrote.Store(true)
		}
	}}
	return httptrace.WithClientTrace(ctx, trace), wrote
}

// noReply marks a timeout that came after the request was written as
// ErrNoReply and returns every other error unchanged.
func noReply(err error, wrote bool) error {
	var t interface{ Timeout() bool }
	if !wrote || !errors.As(err, &t) || !t.Timeout() {
		return err
	}
	return fmt.Errorf("%w: %w", ErrNoReply, err)
}
