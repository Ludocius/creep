package cli

import (
	"context"
	"errors"
	"testing"

	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/gateway/gatewaytest"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/state"
)

// Acceptance (#728): through the real send chain and the production
// gateway, a discovery batch counts as sent only when egress.log holds a
// request line for one of its calls. A batch whose every call the gateway
// refused before that line (consent, budget, an invalid call, a slot wait
// ended by ctx) is neither sent nor cached; sent outranks refused and
// cached, and cached outranks refused.
func TestBatchFateMatchesEgressLog(t *testing.T) {
	e := gatewaytest.New(t, func([]byte) []byte { return []byte("{}") })
	hit := func(state.Key, func() ([]byte, error)) ([]byte, error) { return []byte("{}"), nil }
	live := func(_ state.Key, call func() ([]byte, error)) ([]byte, error) { return call() }
	good := gateway.Call{Endpoint: e.URL() + "/v1/chat/completions", Model: "test-model", Purpose: "discover", Payload: []byte("{}"), ReserveTokens: 10}
	invalid := good
	invalid.Purpose = "" // checkCall refuses an unlabeled call
	type call struct {
		respond responder
		call    gateway.Call
		cancel  bool // ctx ends after the cache check, before the gateway's slot wait
	}
	tests := []struct {
		name      string
		consent   []string // CI policy origins: the only consent
		maxTokens int
		allow     []string
		calls     []call
		want      batchFate
		wantLog   int // request lines in egress.log
		wantRefus int
	}{
		{"consent refused", nil, 1000, []string{e.Host()}, []call{{live, good, false}}, batchNeither, 0, 1},
		{"budget refused", []string{e.URL()}, 1, []string{e.Host()}, []call{{live, good, false}}, batchNeither, 0, 1},
		{"invalid call", []string{e.URL()}, 1000, []string{e.Host()}, []call{{live, invalid, false}}, batchNeither, 0, 1},
		{"slot wait ended by ctx", []string{e.URL()}, 1000, []string{e.Host()}, []call{{live, good, true}}, batchNeither, 0, 1},
		{"transport error after the request line", []string{e.URL()}, 1000, []string{"127.0.0.1:1"}, []call{{live, good, false}}, batchSent, 1, 0},
		{"success", []string{e.URL()}, 1000, []string{e.Host()}, []call{{live, good, false}}, batchSent, 1, 0},
		{"cached hit", nil, 1000, []string{e.Host()}, []call{{hit, good, false}}, batchCached, 0, 0},
		{"refused, then sent", []string{e.URL()}, 1000, []string{e.Host()}, []call{{live, invalid, false}, {live, good, false}}, batchSent, 1, 1},
		{"sent, then refused", []string{e.URL()}, 1000, []string{e.Host()}, []call{{live, good, false}, {live, invalid, false}}, batchSent, 1, 1},
		{"cached, then refused", nil, 1000, []string{e.Host()}, []call{{hit, good, false}, {live, good, false}}, batchCached, 0, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			gw := statsTransport(t, dir, tt.consent, tt.maxTokens, tt.allow)
			st := newRunStats(nil)
			ctx := discover.WithBatch(context.Background(), 5)
			for _, c := range tt.calls {
				send := st.countRequests(respondingSend(c.respond, st.countSent(endedBeforeGateway(gw, c.cancel))))
				_, _ = send(ctx, c.call)
			}
			logged := egressRequests(t, dir)
			got := st.batchOrigin(5)
			if got != tt.want || logged != tt.wantLog || st.refused != tt.wantRefus {
				t.Fatalf("batch fate %d, egress.log %d requests, refused %d; want fate %d, %d requests, refused %d",
					got, logged, st.refused, tt.want, tt.wantLog, tt.wantRefus)
			}
			if (got == batchSent) != (logged > 0) {
				t.Errorf("batch fate %d disagrees with egress.log's %d request lines", got, logged)
			}
		})
	}
}

// endedBeforeGateway ends the call's context just before the gateway when cancel
// is set: the scan deadline passing after the cache check, so the gateway's
// slot wait returns the ctx error with ErrNotSent.
func endedBeforeGateway(send models.SendFunc, cancel bool) models.SendFunc {
	if !cancel {
		return send
	}
	return func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
		ctx, stop := context.WithCancel(ctx)
		stop()
		r, err := send(ctx, c)
		if err != nil && !errors.Is(err, context.Canceled) {
			return r, errors.Join(err, errors.New("want the slot wait's context.Canceled"))
		}
		return r, err
	}
}
