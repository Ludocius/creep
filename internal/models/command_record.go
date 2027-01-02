package models

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

// ErrEnvelopeRecord means a CLI's stdout cannot be stored as a replay
// fixture: it is not one envelope object the parser reads, or its reduced
// form would read differently.
var ErrEnvelopeRecord = errors.New("envelope cannot be recorded")

// jsonNull stands for a value the parser refuses: a reduced envelope keeps
// it refused rather than dropping it, so it reads the same.
var jsonNull = json.RawMessage("null")

// RecordedEnvelope is a CLI's stdout reduced to what a replay fixture
// stores (ADR 0038 #644 amendment): only the fields envelope's parser
// reads, the text and the token counts. It is an allowlist, so the session
// identifiers, cost, timings and anything a later CLI adds (session_id,
// uuid, total_cost_usd, duration_ms, costUSD, totalLatencyMs…) never reach
// a fixture. A value the parser refuses stays refused (null), and the
// reduced envelope must give the same reply and bill as stdout, or it is
// refused: a replay runs the real parser on what the CLI said. Stdout the
// parser refuses as a whole (not one object, a duplicate key, trailing
// data) is refused too, since it is the CLI failing, not the model.
func RecordedEnvelope(envelope string, stdout []byte) ([]byte, error) {
	m, ok := envelopeObject(stdout)
	if !ok {
		return nil, fmt.Errorf("%w: %s stdout is not one envelope object", ErrEnvelopeRecord, envelope)
	}
	var reduced map[string]json.RawMessage
	switch envelope {
	case EnvelopeClaudeJSON:
		reduced = reduceClaude(m)
	case EnvelopeGeminiJSON:
		reduced = reduceGemini(m)
	case EnvelopeAntigravityJSON:
		reduced = reduceAntigravity(m)
	default:
		return nil, fmt.Errorf("%w: envelope %q: want %s, %s or %s", ErrEnvelopeRecord, envelope, EnvelopeClaudeJSON, EnvelopeGeminiJSON, EnvelopeAntigravityJSON)
	}
	out, err := json.Marshal(reduced)
	if err != nil {
		return nil, fmt.Errorf("record %s: %w", envelope, err)
	}
	if !sameReading(commandWire{envelope: envelope}, stdout, out) {
		return nil, fmt.Errorf("%w: the reduced %s envelope reads differently", ErrEnvelopeRecord, envelope)
	}
	return out, nil
}

// sameReading reports whether a and b give the same reply and bill.
func sameReading(w commandWire, a, b []byte) bool {
	ra, errA := w.parse(a, StructuredPrompt)
	rb, errB := w.parse(b, StructuredPrompt)
	ua, okA := w.usage(a)
	ub, okB := w.usage(b)
	return errors.Is(errA, errB) && errors.Is(errB, errA) && bytes.Equal(ra.content, rb.content) &&
		ra.problem == rb.problem && ua == ub && okA == okB
}

// reduceClaude keeps type, subtype, is_error, result, the four usage
// counts and the four counts of each modelUsage entry (parseClaude,
// claudeUsage). is_error is false only when stdout said false.
func reduceClaude(m map[string]json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{"is_error": json.RawMessage("true")}
	if string(bytes.TrimSpace(m["is_error"])) == "false" {
		out["is_error"] = json.RawMessage("false")
	}
	keepStrings(out, m, "type", "subtype", "result")
	if _, ok := m["usage"]; ok {
		out["usage"] = reduceObject(m, "usage", func(u map[string]json.RawMessage) map[string]json.RawMessage {
			return keepCounts(u, "input_tokens", "cache_creation_input_tokens", "cache_read_input_tokens", "output_tokens")
		})
	}
	if _, ok := m["modelUsage"]; ok {
		out["modelUsage"] = reduceEach(m, "modelUsage", func(mu map[string]json.RawMessage) map[string]json.RawMessage {
			return keepCounts(mu, "inputTokens", "cacheCreationInputTokens", "cacheReadInputTokens", "outputTokens")
		})
	}
	return out
}

// reduceGemini keeps response, an error's presence (its content dropped)
// and stats.models.<name>.tokens with the five counts geminiUsage reads.
func reduceGemini(m map[string]json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	keepStrings(out, m, "response")
	if raw, ok := m["error"]; ok && string(raw) != "null" {
		out["error"] = json.RawMessage("{}")
	}
	if _, ok := m["stats"]; ok {
		out["stats"] = reduceObject(m, "stats", reduceGeminiStats)
	}
	return out
}

// reduceAntigravity keeps status, response, an error's presence and the
// four counts antigravityUsage reads.
func reduceAntigravity(m map[string]json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	keepStrings(out, m, "status", "response")
	if raw, ok := m["error"]; ok && string(raw) != "null" {
		out["error"] = json.RawMessage("{}")
	}
	if _, ok := m["usage"]; ok {
		out["usage"] = reduceObject(m, "usage", func(u map[string]json.RawMessage) map[string]json.RawMessage {
			return keepCounts(u, "input_tokens", "cache_read_tokens", "output_tokens", "total_tokens")
		})
	}
	return out
}

func reduceGeminiStats(stats map[string]json.RawMessage) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	if _, ok := stats["models"]; !ok {
		return out
	}
	out["models"] = reduceEach(stats, "models", func(model map[string]json.RawMessage) map[string]json.RawMessage {
		kept := map[string]json.RawMessage{}
		if _, ok := model["tokens"]; ok {
			kept["tokens"] = reduceObject(model, "tokens", func(t map[string]json.RawMessage) map[string]json.RawMessage {
				return keepCounts(t, "prompt", "tool", "candidates", "thoughts", "total")
			})
		}
		return kept
	})
	return out
}

// keepStrings copies each key of m that holds a JSON string; one that
// holds anything else reads as absent to textAt, so it is dropped.
func keepStrings(out, m map[string]json.RawMessage, keys ...string) {
	for _, k := range keys {
		if s, ok := textAt(m, k); ok {
			out[k] = mustString(s)
		}
	}
}

// keepCounts copies each count under keys, in its canonical spelling, and
// a refused one as null.
func keepCounts(m map[string]json.RawMessage, keys ...string) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	for _, k := range keys {
		if _, present := m[k]; !present {
			continue
		}
		out[k] = jsonNull
		if n, ok := countAt(m, k, false); ok {
			out[k] = json.RawMessage(strconv.FormatInt(n, 10))
		}
	}
	return out
}

// reduceObject is reduce of the object under key, or null when the parser
// would not read it as one.
func reduceObject(m map[string]json.RawMessage, key string, reduce func(map[string]json.RawMessage) map[string]json.RawMessage) json.RawMessage {
	obj, ok := objectAt(m, key)
	if !ok {
		return jsonNull
	}
	return mustObject(reduce(obj))
}

// reduceEach is reduceObject of every entry of the object under key: the
// entries are keyed by model name.
func reduceEach(m map[string]json.RawMessage, key string, reduce func(map[string]json.RawMessage) map[string]json.RawMessage) json.RawMessage {
	return reduceObject(m, key, func(entries map[string]json.RawMessage) map[string]json.RawMessage {
		out := make(map[string]json.RawMessage, len(entries))
		for name := range entries {
			out[name] = reduceObject(entries, name, reduce)
		}
		return out
	})
}

// mustString and mustObject marshal values json.Marshal cannot fail on: a
// string, and a map of string to already valid raw JSON.
func mustString(s string) json.RawMessage {
	out, _ := json.Marshal(s)
	return out
}

func mustObject(m map[string]json.RawMessage) json.RawMessage {
	out, _ := json.Marshal(m)
	return out
}
