package gatewaytest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/presets"
)

// Reducer turns a CLI's stdout into what a fixture stores for envelope:
// models.RecordedEnvelope, which the reader passes in, since gatewaytest
// (layer 3) may not import models.
type Reducer func(envelope string, stdout []byte) ([]byte, error)

// sessionFields name a run, a session or an account, or change on every
// run, in a CLI's envelope (#644): claude's session_id, uuid,
// total_cost_usd, duration_ms, duration_api_ms, num_turns and costUSD,
// gemini's session_id and totalLatencyMs, and their other spellings. A
// committed command reply holds none of them at any depth; envelopeShapes
// refuses them and every other field too, this list names the refusal.
var sessionFields = map[string]bool{
	"session_id": true, "sessionId": true, "uuid": true,
	"total_cost_usd": true, "costUSD": true, "cost_usd": true,
	"duration_ms": true, "duration_api_ms": true, "durationMs": true, "totalLatencyMs": true,
	"num_turns": true, "numTurns": true,
}

// shape is the fields a recorded envelope may hold: a nil shape is a
// scalar, a key "*" stands for any key (a model name).
type shape map[string]shape

func counts(keys ...string) shape {
	s := shape{}
	for _, k := range keys {
		s[k] = nil
	}
	return s
}

// envelopeShapes are the fields each envelope's parser reads (internal/
// models command_cli.go), written out again here so the hygiene check does
// not trust the reduction it checks.
var envelopeShapes = map[string]shape{
	presets.OutputClaudeJSON: {
		"type": nil, "subtype": nil, "is_error": nil, "result": nil,
		"usage":      counts("input_tokens", "cache_creation_input_tokens", "cache_read_input_tokens", "output_tokens"),
		"modelUsage": {"*": counts("inputTokens", "cacheCreationInputTokens", "cacheReadInputTokens", "outputTokens")},
	},
	presets.OutputGeminiJSON: {
		"response": nil, "error": shape{},
		"stats": {"models": {"*": {"tokens": counts("prompt", "tool", "candidates", "thoughts", "total")}}},
	},
}

// RecordedCommandReply is what a live command recording stores of the
// CLI's reply r: stdout as is with no envelope, else reduce's envelope,
// and then only if CheckEnvelopeReplyHygiene passes. An envelope with no
// reducer is refused.
func RecordedCommandReply(envelope string, reduce Reducer, r *gateway.Reply) (*gateway.Reply, error) {
	body := r.Body
	if envelope != "" {
		if reduce == nil {
			return nil, fmt.Errorf("live command reply: envelope %q has no reducer", envelope)
		}
		reduced, err := reduce(envelope, body)
		if err != nil {
			return nil, fmt.Errorf("live command reply: %w", err)
		}
		body = reduced
	}
	if err := CheckEnvelopeReplyHygiene(envelope, body); err != nil {
		return nil, fmt.Errorf("live command reply: %w", err)
	}
	return &gateway.Reply{ID: "live", Status: r.Status, Body: body}, nil
}

// CheckEnvelopeReplyHygiene is CheckCommandReplyHygiene for a reply
// recorded through envelope (empty: stdout itself). An envelope must be
// already reduced: one compact JSON object, keys sorted and unique, holding
// no session field and nothing its parser does not read, whose model text
// passes CheckCommandReplyHygiene as the bare stdout of the text contract
// would.
func CheckEnvelopeReplyHygiene(envelope string, body []byte) error {
	want, known := envelopeShapes[envelope]
	if !known && envelope != "" {
		return fmt.Errorf("envelope %q: want %s, %s or none", envelope, presets.OutputClaudeJSON, presets.OutputGeminiJSON)
	}
	if err := CheckCommandReplyHygiene(body); err != nil || envelope == "" {
		return err
	}
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		return fmt.Errorf("reply envelope: %w", err)
	}
	if err := checkShape(v, want, envelope); err != nil {
		return err
	}
	// The reduction marshals sorted maps, so anything else (a duplicate
	// key, which the parser refuses, spacing, another order) was not made
	// by it.
	if canon, err := json.Marshal(v); err != nil || !bytes.Equal(canon, body) {
		return errors.New("reply envelope is not in its reduced form")
	}
	text, _ := v["result"].(string)
	if s, ok := v["response"].(string); ok {
		text = s
	}
	if err := CheckCommandReplyHygiene([]byte(text)); err != nil {
		return fmt.Errorf("model text in the envelope: %w", err)
	}
	return nil
}

// checkShape refuses a field of v that s does not list, an array, and an
// object where s wants a scalar; null stands anywhere (a value the parser
// refuses, kept refused).
func checkShape(v any, s shape, path string) error {
	switch t := v.(type) {
	case map[string]any:
		if s == nil {
			return fmt.Errorf("reply envelope: %s must not be an object", path)
		}
		for k, child := range t {
			sub, ok := s[k]
			if !ok {
				sub, ok = s["*"]
			}
			if !ok {
				return fmt.Errorf("reply envelope: %s holds %q, which its parser does not read", path, k)
			}
			if err := checkShape(child, sub, path+"."+k); err != nil {
				return err
			}
		}
	case []any:
		return fmt.Errorf("reply envelope: %s must not be an array", path)
	}
	return nil
}

// sessionField is the first session field of a JSON body at any depth, or
// "" when it has none or is not JSON.
func sessionField(body []byte) string {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	return findSessionField(v)
}

func findSessionField(v any) string {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			if sessionFields[k] {
				return k
			}
			if f := findSessionField(child); f != "" {
				return f
			}
		}
	case []any:
		for _, child := range t {
			if f := findSessionField(child); f != "" {
				return f
			}
		}
	}
	return ""
}

// errSessionField wraps the refusal of a reply that holds a session field.
var errSessionField = errors.New("reply holds a session field")

// validEnvelope reports whether e names a preset output a recording knows.
func validEnvelope(e string) bool {
	_, ok := envelopeShapes[e]
	return ok || e == ""
}
