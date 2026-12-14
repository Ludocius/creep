package gateway

import (
	"math"
	"strings"
)

// BytesPerTenTokens is the ratio creep forecasts tokens from bytes with:
// about 4.5 bytes per token. `creep estimate` and the planner count an HTTP
// call by it (CallTokens); a command call is charged and planned by its
// Pricing instead (#488, #561), since the ratio is typical, not a bound.
const BytesPerTenTokens = 45

// CommandOverheadTokens is what a command call is charged, and reserves,
// on top of the bytes it sends and receives: the tokens a CLI spends that
// stdin and stdout never show (its own system prompt, hidden reasoning).
// Measured on 1,582 claude -p calls of creep runs (Claude Code 2.1.327 and
// 2.1.337, Opus, Sonnet and Haiku, testdata/command_usage): the provider
// billed at most 10,337 tokens past the bytes, 1,951 under this, except
// one call the CLI answered in two internal turns (#488).
const CommandOverheadTokens = 12_288

// Pricing is how the planner and estimate count a call, and what Exec
// charges it once it succeeds. It is chosen from the operator's model
// config, never from repository text.
type Pricing uint8

const (
	// PriceHTTP: the provider reports usage; a call is counted at
	// BytesPerTenTokens and reserves a token per byte.
	PriceHTTP Pricing = iota
	// PriceCommandBound: a model CLI that reports no usage is charged
	// the #488 bound, a token per byte each way plus
	// CommandOverheadTokens, which is also what it reserves.
	PriceCommandBound
	// PriceCommandReported: a model CLI whose envelope reports usage
	// (call.Usage set, #561) is charged that count when it is plausible
	// (plausibleCommandUsage), else the #488 bound. It reserves the bound
	// and is counted at what it settles to: its bytes at
	// BytesPerTenTokens plus CommandOverheadTokens.
	PriceCommandReported
)

// CallPricing is the Pricing of a call: a command endpoint whose adapter
// reads usage from stdout (call.Usage set) is PriceCommandReported.
func CallPricing(c Call) Pricing {
	switch {
	case !IsCommandEndpoint(c.Endpoint):
		return PriceHTTP
	case c.Usage != nil:
		return PriceCommandReported
	}
	return PriceCommandBound
}

// Command reports whether p is a model CLI's.
func (p Pricing) Command() bool { return p != PriceHTTP }

// commandUsage is the token count a finished command call charges: the
// CLI's own when call.Usage reads one from stdout and it is plausible,
// else a bound from the bytes sent and received (estimated true),
// commandTokens. A failed run returns nil, which keeps the reservation
// spent: a CLI that timed out or used a tool may have spent more than its
// stdout shows.
func commandUsage(call Call, body []byte, runErr error) (used *Usage, estimated bool) {
	if runErr != nil {
		return nil, false
	}
	if u := reportedUsage(call, body, nil); u != nil && plausibleCommandUsage(*u, len(call.Payload)) {
		return u, false
	}
	return &Usage{InputTokens: commandTokens(len(call.Payload)), OutputTokens: len(body)}, true
}

// commandTokens bounds the input tokens a command call is billed: one per
// byte sent, since every token of a byte-level BPE or byte-fallback
// tokenizer (Claude, GPT, Gemini) covers at least one byte, whatever the
// text (code, CJK, base64, random bytes), plus CommandOverheadTokens. It is
// also what Exec adds to a call's reservation, so the reservation covers
// the charge. The sum stays within a 32-bit int.
func commandTokens(n int) int {
	return min(max(n, 0), math.MaxInt32-CommandOverheadTokens) + CommandOverheadTokens
}

// IsCommandEndpoint reports whether endpoint is a command model's
// ("command://..."), the endpoints Exec charges by commandUsage.
func IsCommandEndpoint(endpoint string) bool {
	return strings.HasPrefix(endpoint, commandScheme)
}

// SendTokens is what n more bytes sent add to a call's settled cost: a
// token per byte for a CLI charged the bound, as the gateway charges it,
// else EstimateTokens, since the provider or the CLI reports its usage.
func SendTokens(p Pricing, n int) int {
	if p == PriceCommandBound {
		return max(n, 0)
	}
	return EstimateTokens(n)
}

// CallTokens is what a call sending n bytes and answering with reply
// tokens settles to, the cost the planner and estimate count a call at
// (#520, #488, #561): the bytes at BytesPerTenTokens plus the reply for
// HTTP; exactly the #488 charge for PriceCommandBound; and for
// PriceCommandReported the bytes at the ratio plus the reply plus
// CommandOverheadTokens for what the CLI adds unseen. At most 2^31-1.
func CallTokens(p Pricing, n, reply int) int {
	in := EstimateTokens(n)
	switch p {
	case PriceCommandBound:
		in = commandTokens(n)
	case PriceCommandReported:
		in = cappedSum(in, CommandOverheadTokens)
	}
	return cappedSum(in, max(reply, 0))
}

// ReservedTokens is what the budget reserves for a call whose
// Call.ReserveTokens is reserve: Exec adds CommandOverheadTokens to every
// command call's, reported usage or not, so admission is the #488 bound.
func ReservedTokens(p Pricing, reserve int) int {
	if p.Command() {
		return commandTokens(reserve)
	}
	return reserve
}

// cappedSum adds two counts of at most 2^31-1 each, capped at 2^31-1.
func cappedSum(a, b int) int {
	return int(min(int64(a)+int64(b), math.MaxInt32))
}

// EstimateTokens rounds n bytes up to tokens at BytesPerTenTokens; zero or
// less is 0. It divides before it multiplies, so no byte count a 32-bit
// int holds can overflow.
func EstimateTokens(n int) int {
	if n <= 0 {
		return 0
	}
	return n/BytesPerTenTokens*10 + ((n%BytesPerTenTokens)*10+BytesPerTenTokens-1)/BytesPerTenTokens
}
