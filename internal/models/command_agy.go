package models

import "github.com/Ludocius/creep/internal/gateway"

// parseAntigravity reads `agy --output-format json`: {"status":"SUCCESS",
// "response":"<text>","usage":{...},...}, with "error" only on failure
// (antigravity.google/docs/cli/headless). Another status, or any error, is
// ErrCommandReported; a missing response is a malformed reply.
func parseAntigravity(body []byte) (reply, error) {
	m, ok := envelopeObject(body)
	if !ok {
		return reply{}, ErrMalformedReply
	}
	status, ok := textAt(m, "status")
	if !ok {
		return reply{}, ErrMalformedReply
	}
	if raw, present := m["error"]; status != "SUCCESS" || (present && string(raw) != "null") {
		return reply{}, ErrCommandReported
	}
	text, ok := textAt(m, "response")
	if !ok {
		return reply{}, ErrMalformedReply
	}
	return textReply([]byte(text)), nil
}

// antigravityUsage is the bill in "usage", which sums every model request
// of the run. input_tokens leaves cached tokens out, so cache_read_tokens is
// added; thinking_tokens is part of output_tokens, so it is not. total_tokens
// is input plus output without the cache; when it says more, the difference
// is charged as input. All three were measured with agy 1.6.7 (#337). A
// missing or mistyped count reports none.
func antigravityUsage(body []byte) (gateway.Usage, bool) {
	m, ok := envelopeObject(body)
	if !ok {
		return gateway.Usage{}, false
	}
	u, ok := objectAt(m, "usage")
	if !ok {
		return gateway.Usage{}, false
	}
	in, okIn := countAt(u, "input_tokens", false)
	cached, okCached := countAt(u, "cache_read_tokens", false)
	out, okOut := countAt(u, "output_tokens", false)
	total, okTotal := countAt(u, "total_tokens", true)
	if !okIn || !okCached || !okOut || !okTotal {
		return gateway.Usage{}, false
	}
	text, _ := textAt(m, "response")
	return envelopeUsage(in+cached+max(total-in-out, 0), out, text)
}
