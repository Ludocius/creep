package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/state"
)

// #716 T1: the scan's send chain marks a discovery batch sent only when a
// call reached the transport, cached only when the run-state cache served
// its reply, and neither when it was a replay miss or the deadline had
// passed, so the report never claims the cache served a batch it did not.
func TestBatchFateFollowsTheSendChain(t *testing.T) {
	hit := func(state.Key, func() ([]byte, error)) ([]byte, error) { return []byte("{}"), nil }
	live := func(_ state.Key, call func() ([]byte, error)) ([]byte, error) { return call() }
	miss := func(state.Key, func() ([]byte, error)) ([]byte, error) {
		return nil, errors.New("replay: no recording")
	}
	ok := func(context.Context, gateway.Call) (*gateway.Reply, error) {
		return &gateway.Reply{Status: 200, Body: []byte("{}")}, nil
	}
	down := func(context.Context, gateway.Call) (*gateway.Reply, error) {
		return nil, errors.New("connection refused")
	}
	type call struct {
		respond   responder
		transport func(context.Context, gateway.Call) (*gateway.Reply, error)
	}
	tests := []struct {
		name     string
		calls    []call
		deadline bool
		want     batchFate
	}{
		{"served from the cache", []call{{hit, ok}}, false, batchCached},
		{"sent", []call{{live, ok}}, false, batchSent},
		{"sent, transport failed", []call{{live, down}}, false, batchSent},
		{"replay miss", []call{{miss, ok}}, false, batchNeither},
		{"deadline passed before the call", []call{{hit, ok}}, true, batchNeither},
		{"one sample cached, one sent", []call{{hit, ok}, {live, ok}}, false, batchSent},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := newRunStats(nil)
			ctx, cancel := context.WithCancel(discover.WithBatch(context.Background(), 3))
			defer cancel()
			if tt.deadline {
				cancel()
			}
			for _, c := range tt.calls {
				send := st.countRequests(respondingSend(c.respond, st.countSent(c.transport)))
				_, _ = send(ctx, gateway.Call{Purpose: "discover", Payload: []byte("p")})
			}
			if got := st.batchOrigin(3); got != tt.want {
				t.Errorf("batch fate %d, want %d", got, tt.want)
			}
			if got := st.batchOrigin(0); got != batchNeither {
				t.Errorf("batch 0 (not discovery) marked %d", got)
			}
		})
	}
}
