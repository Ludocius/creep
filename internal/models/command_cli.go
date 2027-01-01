package models

import (
	"bytes"
	"encoding/json"

	"github.com/Ludocius/creep/internal/gateway"
)

// parseClaude reads `claude -p --output-format json`: {"type":"result",
// "subtype":"success","is_error":false,"result":"<text>","usage":{...},
// "modelUsage":{...},...} (code.claude.com/docs/en/headless and the Agent
// SDK's SDKResultMessage). An error result is ErrCommandReported, any other
// shape a malformed reply.
func parseClaude(body []byte) (reply, error) {
	m, ok := envelopeObject(body)
	if !ok {
		return reply{}, ErrMalformedReply
	}
	if kind, _ := textAt(m, "type"); kind != "result" {
		return reply{}, ErrMalformedReply
	}
	subtype, _ := textAt(m, "subtype")
	if subtype != "success" || string(bytes.TrimSpace(m["is_error"])) != "false" {
		return reply{}, ErrCommandReported
	}
	text, ok := textAt(m, "result")
	if !ok {
		return reply{}, ErrMalformedReply
	}
	return textReply([]byte(text)), nil
}

// claudeUsage is the larger of the two bills the result reports: "usage"
// (input, cache creation and cache read tokens in, output tokens out, as
// the #488 sample counted them) and the sum of "modelUsage" over every
// model the CLI called, side calls included. thinkingTokens and the
// ephemeral cache counts break down outputTokens and
// cacheCreationInputTokens, so they are not added again. A field of the
// wrong type or a missing input or output count reports none.
func claudeUsage(body []byte) (gateway.Usage, bool) {
	m, ok := envelopeObject(body)
	if !ok {
		return gateway.Usage{}, false
	}
	u, ok := objectAt(m, "usage")
	if !ok {
		return gateway.Usage{}, false
	}
	in, okIn := sumCounts(u, "input_tokens", "cache_creation_input_tokens", "cache_read_input_tokens")
	out, okOut := countAt(u, "output_tokens", false)
	if !okIn || !okOut {
		return gateway.Usage{}, false
	}
	if _, present := m["modelUsage"]; present {
		mIn, mOut, ok := claudeModelUsage(m)
		if !ok {
			return gateway.Usage{}, false
		}
		in, out = max(in, mIn), max(out, mOut)
	}
	text, _ := textAt(m, "result")
	return envelopeUsage(in, out, text)
}

func claudeModelUsage(m map[string]json.RawMessage) (in, out int64, ok bool) {
	models, ok := objectAt(m, "modelUsage")
	if !ok {
		return 0, 0, false
	}
	for name := range models {
		mu, ok := objectAt(models, name)
		if !ok {
			return 0, 0, false
		}
		i, okIn := sumCounts(mu, "inputTokens", "cacheCreationInputTokens", "cacheReadInputTokens")
		o, okOut := countAt(mu, "outputTokens", false)
		if !okIn || !okOut {
			return 0, 0, false
		}
		in, out = in+i, out+o
	}
	return in, out, true
}

// parseGemini reads `gemini --output-format json`: {"response":"<text>",
// "stats":{...},"error":{...}} (Gemini CLI headless mode). An "error"
// object is ErrCommandReported, a missing response a malformed reply.
func parseGemini(body []byte) (reply, error) {
	m, ok := envelopeObject(body)
	if !ok {
		return reply{}, ErrMalformedReply
	}
	if raw, present := m["error"]; present && string(raw) != "null" {
		return reply{}, ErrCommandReported
	}
	text, ok := textAt(m, "response")
	if !ok {
		return reply{}, ErrMalformedReply
	}
	return textReply([]byte(text)), nil
}

// geminiUsage sums stats.models.<name>.tokens over every model the CLI
// called, its routing and side calls included: prompt (cached tokens are
// part of it) plus tool-use prompt tokens in, candidates plus thoughts
// out, as tools/commandusage counts a gemini bill (#560). When "total"
// says more, the difference is charged as input. No model, or a missing
// prompt or candidates count, reports none.
func geminiUsage(body []byte) (gateway.Usage, bool) {
	m, ok := envelopeObject(body)
	if !ok {
		return gateway.Usage{}, false
	}
	stats, ok := objectAt(m, "stats")
	if !ok {
		return gateway.Usage{}, false
	}
	models, ok := objectAt(stats, "models")
	if !ok || len(models) == 0 {
		return gateway.Usage{}, false
	}
	var in, out int64
	for name := range models {
		i, o, ok := geminiModelTokens(models, name)
		if !ok {
			return gateway.Usage{}, false
		}
		in, out = in+i, out+o
	}
	text, _ := textAt(m, "response")
	return envelopeUsage(in, out, text)
}

func geminiModelTokens(models map[string]json.RawMessage, name string) (in, out int64, ok bool) {
	model, ok := objectAt(models, name)
	if !ok {
		return 0, 0, false
	}
	tokens, ok := objectAt(model, "tokens")
	if !ok {
		return 0, 0, false
	}
	in, okIn := sumCounts(tokens, "prompt", "tool")
	out, okOut := sumCounts(tokens, "candidates", "thoughts")
	total, okTotal := countAt(tokens, "total", true)
	if !okIn || !okOut || !okTotal {
		return 0, 0, false
	}
	return in + max(total-in-out, 0), out, true
}
