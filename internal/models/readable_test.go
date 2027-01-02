package models

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/gateway"
)

// Readable and Complete agree on every envelope (#832 review T1), and only
// an error the CLI reports itself is tried again, as its non-zero exit is.
func TestEnvelopeErrors(t *testing.T) {
	const usageLimit = `{"type":"result","subtype":"success","is_error":true,"result":"usage limit"}`
	tests := []struct {
		name, contract, envelope, body string
		readable                       bool
		calls                          int
	}{
		{"claude answer", "command", EnvelopeClaudeJSON, claudeText(`{\"vulnerable\":true,\"class\":\"sqli\"}`), true, 1},
		{"claude prose", "command", EnvelopeClaudeJSON, claudeText("I cannot"), true, 1},
		{"claude is_error", "command", EnvelopeClaudeJSON, usageLimit, false, 3},
		{"claude error subtype", "command", EnvelopeClaudeJSON, `{"type":"result","subtype":"error_during_execution","is_error":false}`, false, 3},
		{"claude is_error missing", "command", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","result":"x"}`, false, 3},
		{"claude another type", "command", EnvelopeClaudeJSON, `{"type":"system","is_error":true}`, false, 1},
		{"claude not JSON", "command", EnvelopeClaudeJSON, "usage limit", false, 1},
		{"gemini error", "command", EnvelopeGeminiJSON, `{"error":{"code":429}}`, false, 3},
		{"gemini no response", "command", EnvelopeGeminiJSON, `{"stats":{}}`, false, 1},
		{"antigravity error", "command", EnvelopeAntigravityJSON, `{"status":"ERROR","error":"quota"}`, false, 3},
		{"antigravity no status", "command", EnvelopeAntigravityJSON, `{"response":"x"}`, false, 1},
		{"bare text has no envelope", "command", EnvelopeText, usageLimit, true, 1},
		{"openai error body", "openai", "", `{"error":{"message":"overloaded"}}`, false, 1},
		{"openai page", "openai", "", "<html>", false, 1},
		{"openai prose", "openai", "", openAIText("no", "stop"), true, 1},
		{"anthropic error body", "anthropic", "", `{"type":"error","error":{"type":"overloaded_error"}}`, false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			opts := Options{
				Contract: tt.contract, Endpoint: "https://api.example", Model: "m", Structured: StructuredPrompt,
				MaxOutputTokens: testMaxOutput, Envelope: tt.envelope,
				Send: func(context.Context, gateway.Call) (*gateway.Reply, error) {
					calls++
					return &gateway.Reply{Status: 200, Body: []byte(tt.body)}, nil
				},
			}
			if tt.contract == "command" {
				opts.Endpoint = "command://cli/0123456789abcdef"
			}
			h, err := NewHTTP(opts)
			if err != nil {
				t.Fatal(err)
			}
			h = h.RetryFailures(FailureRetry{Waits: testWaits, Sleep: func(context.Context, time.Duration) error { return nil }})
			_, err = Complete[verdict](context.Background(), h, testRequest())
			if got := opts.Readable([]byte(tt.body)); got != tt.readable || errors.Is(err, ErrMalformedReply) == got {
				t.Errorf("Readable = %v, want %v; Complete: %v", got, tt.readable, err)
			}
			if got := opts.CommandReported([]byte(tt.body)); got != (tt.calls == 3) {
				t.Errorf("CommandReported = %v", got)
			}
			if calls != tt.calls {
				t.Errorf("%d calls, want %d", calls, tt.calls)
			}
		})
	}
	if (Options{Contract: "nope"}).Readable([]byte("{}")) {
		t.Error("an unknown contract reads a reply")
	}
}
