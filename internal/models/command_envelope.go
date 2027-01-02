package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"strconv"

	"github.com/Ludocius/creep/internal/gateway"
)

// Envelopes of the command contract: how a CLI's stdout wraps the model's
// text (ADR 0014 #561 amendment). A preset names its CLI's; a model.run of
// the operator's own has none.
const (
	// EnvelopeText: stdout is the model's text, and the CLI reports no
	// usage, so the gateway charges the #488 bound.
	EnvelopeText = ""
	// EnvelopeClaudeJSON: `claude -p --output-format json`, one result
	// object with the text in "result" and the bill in "usage" and
	// "modelUsage".
	EnvelopeClaudeJSON = "claude-json"
	// EnvelopeGeminiJSON: `gemini --output-format json`, one object with
	// the text in "response" and the bill per model in "stats.models".
	EnvelopeGeminiJSON = "gemini-json"
	// EnvelopeAntigravityJSON: `agy --output-format json`, one object with
	// the text in "response" and the bill in "usage" (#337).
	EnvelopeAntigravityJSON = "antigravity-json"
)

// validEnvelope reports whether e is one NewHTTP knows.
func validEnvelope(e string) bool {
	switch e {
	case EnvelopeText, EnvelopeClaudeJSON, EnvelopeGeminiJSON, EnvelopeAntigravityJSON:
		return true
	}
	return false
}

// envelopeObject decodes stdout as exactly one JSON object, keyed by exact
// name. The CLI writes it, but the model's text sits inside it as a JSON
// string, so the object is read as untrusted all the same: a duplicate key
// at any depth, trailing data or a non-object refuses it, since
// encoding/json would let the last duplicate or a case variant win.
func envelopeObject(body []byte) (map[string]json.RawMessage, bool) {
	t := bytes.TrimSpace(body)
	if len(t) == 0 || t[0] != '{' {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(t))
	var m map[string]json.RawMessage
	if dec.Decode(&m) != nil {
		return nil, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, false
	}
	return m, strictKeys(t, nil) == ""
}

// objectAt decodes the object under key in m; absent or not an object is
// false.
func objectAt(m map[string]json.RawMessage, key string) (map[string]json.RawMessage, bool) {
	raw, ok := m[key]
	if !ok || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return nil, false
	}
	var out map[string]json.RawMessage
	return out, json.Unmarshal(raw, &out) == nil
}

// textAt is the JSON string under key in m.
func textAt(m map[string]json.RawMessage, key string) (string, bool) {
	raw, ok := m[key]
	if !ok || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte(`"`)) {
		return "", false
	}
	var s string
	return s, json.Unmarshal(raw, &s) == nil
}

// countAt reads a token count under key: a plain non-negative integer of
// at most 2^31-1. An absent key is 0 when optional and refused otherwise;
// null, a fraction, an exponent, a string or a negative is always refused,
// so a renamed or retyped field never reads as a zero bill.
func countAt(m map[string]json.RawMessage, key string, optional bool) (int64, bool) {
	raw, ok := m[key]
	if !ok {
		return 0, optional
	}
	n, err := strconv.ParseInt(string(bytes.TrimSpace(raw)), 10, 64)
	if err != nil || n < 0 || n > math.MaxInt32 {
		return 0, false
	}
	return n, true
}

// sumCounts adds the counts under keys in m; the first is required.
func sumCounts(m map[string]json.RawMessage, required string, optional ...string) (int64, bool) {
	total, ok := countAt(m, required, false)
	for _, k := range optional {
		n, okK := countAt(m, k, true)
		total, ok = total+n, ok && okK
	}
	return total, ok
}

// envelopeUsage is the bill a parser read, checked against the reply text:
// the output must cover the text at the gateway's ratio, which every bill
// of the recorded sample did; the gateway checks the input side and the
// cap (#561). Anything else reports no usage and the call is charged the
// #488 bound.
func envelopeUsage(in, out int64, text string) (gateway.Usage, bool) {
	if in > math.MaxInt32 || out > math.MaxInt32 || out < int64(gateway.EstimateTokens(len(text))) {
		return gateway.Usage{}, false
	}
	return validUsage(int(in), int(out))
}

// textReply is the model's text as the text envelope would have returned
// it: an all-blank text is empty, as before.
func textReply(text []byte) reply {
	if len(bytes.TrimSpace(text)) == 0 {
		return reply{problem: reasonEmpty}
	}
	return reply{content: text}
}
