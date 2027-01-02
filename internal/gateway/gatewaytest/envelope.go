package gatewaytest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"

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
// gemini's session_id and totalLatencyMs, agy's conversation_id and
// duration_seconds, and their other spellings. A
// committed command reply holds none of them at any depth; envelopeShapes
// refuses them and every other field too, this list names the refusal.
var sessionFields = map[string]bool{
	"session_id": true, "sessionId": true, "uuid": true,
	"total_cost_usd": true, "costUSD": true, "cost_usd": true,
	"duration_ms": true, "duration_api_ms": true, "durationMs": true, "totalLatencyMs": true,
	"num_turns": true, "numTurns": true,
	"conversation_id": true, "duration_seconds": true,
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
	presets.OutputAntigravityJSON: {
		"status": nil, "response": nil, "error": shape{},
		"usage": counts("input_tokens", "cache_read_tokens", "output_tokens", "total_tokens"),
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
		return fmt.Errorf("envelope %q: want %s, %s, %s or none", envelope, presets.OutputClaudeJSON, presets.OutputGeminiJSON, presets.OutputAntigravityJSON)
	}
	if err := CheckCommandReplyHygiene(body); err != nil || envelope == "" {
		return err
	}
	var v map[string]any
	if err := json.Unmarshal(body, &v); err != nil {
		return fmt.Errorf("reply envelope: %w", err)
	}
	if err := checkShape(v, want, envelope, ""); err != nil {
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

// checkShape refuses a field of v that s does not list, an array, and a
// value of the wrong kind: an object where s wants a scalar, a scalar
// other than null where s wants an object (null is a value the parser
// refuses, kept refused), and a leaf leafOK refuses.
func checkShape(v any, s shape, path, key string) error {
	switch t := v.(type) {
	case map[string]any:
		if s == nil {
			return fmt.Errorf("reply envelope: %s must not be an object", path)
		}
		return checkFields(t, s, path)
	case []any:
		return fmt.Errorf("reply envelope: %s must not be an array", path)
	}
	if s != nil && v != nil {
		return fmt.Errorf("reply envelope: %s must be an object or null", path)
	}
	if s == nil && !leafOK(key, v) {
		return fmt.Errorf("reply envelope: %s holds a value its reduction would not write", path)
	}
	return nil
}

// checkFields checks each field of obj against s; a key that only "*"
// matches must look like a model name.
func checkFields(obj map[string]any, s shape, path string) error {
	for k, child := range obj {
		sub, err := fieldShape(s, path, k)
		if err != nil {
			return err
		}
		if err := checkShape(child, sub, path+"."+k, k); err != nil {
			return err
		}
	}
	return nil
}

// fieldShape is the shape s gives key k.
func fieldShape(s shape, path, k string) (shape, error) {
	if sub, ok := s[k]; ok {
		return sub, nil
	}
	sub, ok := s["*"]
	if !ok {
		return nil, fmt.Errorf("reply envelope: %s holds %q, which its parser does not read", path, k)
	}
	if !modelName.MatchString(k) {
		return nil, fmt.Errorf("reply envelope: %s holds %q, which is not a model name", path, k)
	}
	return sub, nil
}

var (
	// resultKind is claude's type or subtype: a short snake_case word
	// (result, success, error_max_turns), never free text.
	resultKind = regexp.MustCompile(`^[a-z_]{1,32}$`)
	// runStatus is agy's status: a short upper-case word (SUCCESS, ERROR).
	runStatus = regexp.MustCompile(`^[A-Z_]{1,32}$`)
	// modelName is a key of modelUsage or stats.models: letters, digits,
	// dots, dashes, underscores and brackets (claude-sonnet-5-5,
	// gemini-2.5-pro), no path, URL, address or space.
	modelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\[\]-]{0,63}$`)
)

// leafOK reports whether v is what the reduction writes under key: a
// result kind, a run status, a boolean is_error, a string text, or else a token count,
// a non-negative integer of at most 2^31-1, or null.
func leafOK(key string, v any) bool {
	switch key {
	case "type", "subtype":
		k, ok := v.(string)
		return ok && resultKind.MatchString(k)
	case "status":
		k, ok := v.(string)
		return ok && runStatus.MatchString(k)
	case "is_error":
		_, ok := v.(bool)
		return ok
	case "result", "response":
		_, ok := v.(string)
		return ok
	}
	if v == nil {
		return true
	}
	n, ok := v.(float64)
	return ok && n >= 0 && n <= math.MaxInt32 && n == math.Trunc(n)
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
