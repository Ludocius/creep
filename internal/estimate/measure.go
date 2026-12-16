package estimate

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
)

// Assumptions estimate prints with its numbers (ADR 0011).
const (
	// ReplyTokens is a typical reader or calibration answer: a short
	// closed-schema JSON object, far below max_tokens.
	ReplyTokens = 40
	// CallSeconds is an assumed round trip of one call to a hosted model,
	// not a measurement. The scan makes one call at a time, so time is
	// calls times this.
	CallSeconds = 5
	// CPUCallSeconds is what one call took on a local CPU model: the
	// 1.5B qwen2.5-coder on Ollama, 4-core laptop, no GPU, calibrated in
	// 20 min 18 s over 108 calls (#367). estimate prints it beside the
	// assumption, because a local model can be twice as slow or more.
	CPUCallSeconds = 11
)

// ErrNoModelCall is what every estimate request returns instead of a reply
// from a model: the send function it reaches has no transport at all.
var ErrNoModelCall = errors.New("estimate makes no model calls")

// Measure adds up the requests a scan would make.
type Measure struct {
	Calls   int // requests the scan would make
	Cached  int // of those, recorded in .creep/cache: served without the model
	InBytes int // request bytes of the uncached ones
	// Settled is what the gateway charges the uncached ones once each
	// reply's count replaces its reservation, gateway.CallTokens: request
	// bytes at the gateway's ratio plus the whole reply cap (#520), or a
	// model CLI's by its pricing (#488, #561), the cost the planner's
	// budget plans a step at.
	Settled int
	// Headroom is the most any one uncached call reserves past what it
	// settles to: the gateway admits a call only while its whole
	// reservation (gateway.ReservedTokens) still fits.
	Headroom int
}

// TokensNeeded is the least budget.max_tokens that admits every uncached
// call counted, one at a time as the scan sends them.
func (r Measure) TokensNeeded() int { return r.Settled + r.Headroom }

// Live is the calls the model would answer: those not served from the cache.
func (r Measure) Live() int { return r.Calls - r.Cached }

// InputTokens is the request bytes at the gateway's typical ratio. A
// command call is charged more: a token per byte plus
// gateway.CommandOverheadTokens (#488).
func (r Measure) InputTokens() int { return gateway.EstimateTokens(r.InBytes) }

// OutputTokens is ReplyTokens per live call.
func (r Measure) OutputTokens() int { return r.Live() * ReplyTokens }

// Duration is CallSeconds per live call.
func (r Measure) Duration() time.Duration {
	return time.Duration(r.Live()) * CallSeconds * time.Second
}

// Plus is r and o together: their counts add up, and the headroom is the
// larger, since the gateway admits one call at a time.
func (r Measure) Plus(o Measure) Measure {
	return Measure{
		Calls: r.Calls + o.Calls, Cached: r.Cached + o.Cached, InBytes: r.InBytes + o.InBytes,
		Settled: r.Settled + o.Settled, Headroom: max(r.Headroom, o.Headroom),
	}
}

// Add counts one uncached call. The reply cap is what the gateway reserves
// past the request bytes (models.Complete reserves both).
func (r *Measure) Add(c gateway.Call) {
	bytes, pricing := len(c.Payload), gateway.CallPricing(c)
	settles := gateway.CallTokens(pricing, bytes, max(c.ReserveTokens-bytes, 0))
	r.InBytes += bytes
	r.Settled += settles
	r.Headroom = max(r.Headroom, gateway.ReservedTokens(pricing, c.ReserveTokens)-settles)
}

// Meter is a models.SendFunc that measures each request and never sends
// it: it holds no client, no dialer and no gateway link. A request the
// scan would serve from .creep/cache gets that recording through Lookup,
// as the scan's does, so what follows from it (sinks the model proposed,
// the retry of an invalid reply) is counted too (#478).
type Meter struct {
	Measure
	// Lookup returns the recording the scan would serve a call from, by
	// the scan's own cache key; nil looks nothing up.
	Lookup func(gateway.Call) ([]byte, bool)
	Reply  *gateway.Reply // canned reply; nil fails every uncached request
}

// Send counts c and answers it from the cache or the canned reply, or
// fails it with ErrNoModelCall. It never sends anything.
func (m *Meter) Send(_ context.Context, c gateway.Call) (*gateway.Reply, error) {
	m.Calls++
	if m.Lookup != nil {
		if body, ok := m.Lookup(c); ok {
			m.Cached++
			return &gateway.Reply{ID: "replay", Status: 200, Body: body}, nil
		}
	}
	m.Add(c)
	if m.Reply == nil {
		return nil, ErrNoModelCall
	}
	return m.Reply, nil
}

// Contract is the wire format estimate measures in: the scan's, or openai
// when the config names none the scan could use.
func Contract(m config.Model) string {
	switch m.Contract {
	case "anthropic", "command":
		return m.Contract
	}
	return "openai"
}

// BadRequest reports an error that means estimate built a request the
// scan would not. Any other is the meter's refusal or a recorded answer
// the scan would count as invalid, never a reason to stop the estimate.
func BadRequest(err error) bool {
	return errors.Is(err, models.ErrRequest) || errors.Is(err, models.ErrOptions)
}

// CannedReply wraps answer, a JSON object, in the reply body of contract,
// so the model client decodes it as it would the model's own reply.
func CannedReply(contract, answer string) []byte {
	var v any
	switch contract {
	case "command":
		return []byte(answer) // a CLI's stdout is the answer itself
	case "anthropic":
		// "output" is the tool the anthropic contract asks the model to call.
		v = map[string]any{"type": "message", "stop_reason": "end_turn", "content": []any{
			map[string]any{"type": "tool_use", "name": "output", "input": json.RawMessage(answer)},
		}}
	default:
		v = map[string]any{"id": "estimate", "object": "chat.completion", "choices": []any{
			map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": answer}},
		}}
	}
	body, err := json.Marshal(v)
	if err != nil {
		panic(err) // only maps, strings and a constant JSON object
	}
	return body
}
