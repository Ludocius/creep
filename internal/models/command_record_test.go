package models

import (
	"errors"
	"strings"
	"testing"
)

// A recorded envelope reads as stdout did, through the real parser: the
// same text and bill from the #561 fixtures, with only parser fields left
// (#644), and reducing it again changes nothing.
func TestRecordedEnvelopeReadsAsStdout(t *testing.T) {
	for _, tt := range []struct{ fixture, envelope string }{
		{"command_claude_json_ok", EnvelopeClaudeJSON},
		{"command_gemini_json_ok", EnvelopeGeminiJSON},
		{"command_antigravity_json_ok", EnvelopeAntigravityJSON},
	} {
		t.Run(tt.envelope, func(t *testing.T) {
			stdout := []byte(loadReplay(t, tt.fixture).replies[0].Body)
			got, err := RecordedEnvelope(tt.envelope, stdout)
			if err != nil {
				t.Fatal(err)
			}
			w := commandWire{envelope: tt.envelope}
			if u, ok := w.usage(got); !ok || u.InputTokens == 0 || !sameReading(w, stdout, got) {
				t.Fatalf("recording reads differently: usage %+v %v", u, ok)
			}
			for _, f := range []string{"session_id", "uuid", "total_cost_usd", "duration_ms", "duration_api_ms", "num_turns", "costUSD", "totalLatencyMs", "conversation_id", "duration_seconds", "service_tier", "contextWindow"} {
				if strings.Contains(string(got), `"`+f+`"`) {
					t.Errorf("recording keeps %q: %s", f, got)
				}
			}
			again, err := RecordedEnvelope(tt.envelope, got)
			if err != nil || string(again) != string(got) {
				t.Fatalf("reduced twice: %s, %v", again, err)
			}
		})
	}
}

// A value the parser refuses stays refused, so an error result or a bill
// the gateway would not charge replays as one; an error's own text is
// dropped.
func TestRecordedEnvelopeKeepsRefusals(t *testing.T) {
	for _, tt := range []struct {
		name, envelope, stdout, want string
	}{
		{"claude error result", EnvelopeClaudeJSON,
			`{"type":"result","subtype":"error_max_turns","is_error":true,"session_id":"s"}`,
			`{"is_error":true,"subtype":"error_max_turns","type":"result"}`},
		{"claude is_error missing", EnvelopeClaudeJSON,
			`{"type":"result","subtype":"success","result":"x"}`,
			`{"is_error":true,"result":"x","subtype":"success","type":"result"}`},
		{"claude retyped count", EnvelopeClaudeJSON,
			`{"type":"result","subtype":"success","is_error":false,"result":"x","usage":{"input_tokens":"3","output_tokens":1.5}}`,
			`{"is_error":false,"result":"x","subtype":"success","type":"result","usage":{"input_tokens":null,"output_tokens":null}}`},
		{"claude modelUsage not an object", EnvelopeClaudeJSON,
			`{"type":"result","subtype":"success","is_error":false,"result":"x","usage":{"input_tokens":3,"output_tokens":1},"modelUsage":[1]}`,
			`{"is_error":false,"modelUsage":null,"result":"x","subtype":"success","type":"result","usage":{"input_tokens":3,"output_tokens":1}}`},
		{"claude result not a string", EnvelopeClaudeJSON,
			`{"type":"result","subtype":"success","is_error":false,"result":{"session_id":"s"}}`,
			`{"is_error":false,"subtype":"success","type":"result"}`},
		{"gemini error with a message", EnvelopeGeminiJSON,
			`{"response":"x","error":{"message":"quota for jane@corp.io","code":429}}`,
			`{"error":{},"response":"x"}`},
		{"gemini null error", EnvelopeGeminiJSON,
			`{"response":"x","error":null}`,
			`{"response":"x"}`},
		{"gemini model without tokens", EnvelopeGeminiJSON,
			`{"response":"x","stats":{"models":{"g":{"api":{"totalLatencyMs":1}}}}}`,
			`{"response":"x","stats":{"models":{"g":{}}}}`},
		{"antigravity error with a message", EnvelopeAntigravityJSON,
			`{"conversation_id":"c","status":"ERROR","response":"","error":"quota for jane@corp.io","usage":{"input_tokens":0,"output_tokens":"0","thinking_tokens":0}}`,
			`{"error":{},"response":"","status":"ERROR","usage":{"input_tokens":0,"output_tokens":null}}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := RecordedEnvelope(tt.envelope, []byte(tt.stdout))
			if err != nil || string(got) != tt.want {
				t.Fatalf("got %s, %v; want %s", got, err, tt.want)
			}
		})
	}
}

// Stdout the parser refuses as a whole, or an envelope it does not know,
// is never recorded.
func TestRecordedEnvelopeRefuses(t *testing.T) {
	for _, tt := range []struct{ name, envelope, stdout string }{
		{"not an object", EnvelopeClaudeJSON, `Please run /login`},
		{"duplicate key", EnvelopeClaudeJSON, `{"type":"result","result":"a","result":"b"}`},
		{"nested duplicate key", EnvelopeGeminiJSON, `{"response":"a","stats":{"models":{},"models":{}}}`},
		{"trailing data", EnvelopeGeminiJSON, `{"response":"a"} {"response":"b"}`},
		{"empty", EnvelopeGeminiJSON, ``},
		{"text envelope", EnvelopeText, `{"verdict":"x"}`},
		{"unknown envelope", "codex-json", `{"response":"a"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got, err := RecordedEnvelope(tt.envelope, []byte(tt.stdout)); !errors.Is(err, ErrEnvelopeRecord) {
				t.Fatalf("recorded %s, %v", got, err)
			}
		})
	}
}
