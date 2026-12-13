package gateway

import "math"

// BytesPerTenTokens is the ratio creep forecasts tokens from bytes with:
// about 4.5 bytes per token. `creep estimate` and the planner use it; the
// gateway no longer charges a command call by it (#488), since it is a
// typical ratio, not a bound.
const BytesPerTenTokens = 45

// CommandOverheadTokens is what a command call is charged, and reserves,
// on top of the bytes it sends and receives: the tokens a CLI spends that
// stdin and stdout never show (its own system prompt, hidden reasoning).
// Measured on 1,582 claude -p calls of creep runs (Claude Code 2.1.327 and
// 2.1.337, Opus, Sonnet and Haiku, testdata/command_usage): the provider
// billed at most 8,997 tokens past the bytes, except one call the CLI
// answered in two internal turns (#488).
const CommandOverheadTokens = 12_288

// commandUsage is the token count a finished command call charges: the
// CLI's own when call.Usage reads one from stdout, else a bound from the
// bytes sent and received (estimated true), commandTokens. A failed run
// returns nil, which keeps the reservation spent: a CLI that timed out or
// used a tool may have spent more than its stdout shows.
func commandUsage(call Call, body []byte, runErr error) (used *Usage, estimated bool) {
	if runErr != nil {
		return nil, false
	}
	if u := reportedUsage(call, body, nil); u != nil {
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

// EstimateTokens rounds n bytes up to tokens at BytesPerTenTokens; zero or
// less is 0. It divides before it multiplies, so no byte count a 32-bit
// int holds can overflow.
func EstimateTokens(n int) int {
	if n <= 0 {
		return 0
	}
	return n/BytesPerTenTokens*10 + ((n%BytesPerTenTokens)*10+BytesPerTenTokens-1)/BytesPerTenTokens
}
