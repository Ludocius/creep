package models

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/gateway"
)

const testCommandEndpoint = "command://fake-0123456789abcdef"

func newEnvelopeHTTP(t *testing.T, envelope string, retries int, send SendFunc) *HTTP {
	t.Helper()
	h, err := NewHTTP(Options{
		Contract: "command", Endpoint: testCommandEndpoint, Model: "fake-cli", Structured: StructuredPrompt,
		MaxOutputTokens: testMaxOutput, Retries: retries, Envelope: envelope, Send: send,
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// Acceptance (#561): each CLI envelope's replay fixture yields the model's
// text exactly as the text contract did (the same verdict from the same
// text alone on stdout) and the bill the CLI reports, which the call
// carries to the gateway; without an envelope a call carries no reader, so
// the gateway prices it at the #488 bound.
func TestCommandEnvelopeReplay(t *testing.T) {
	tests := []struct {
		fixture  string
		envelope string
		want     gateway.Usage
	}{
		{"command_claude_json_ok", EnvelopeClaudeJSON, gateway.Usage{InputTokens: 3 + 1404 + 5050, OutputTokens: 45}},
		{"command_gemini_json_ok", EnvelopeGeminiJSON, gateway.Usage{InputTokens: 6890 + 512, OutputTokens: 52 + 189 + 8}},
		{"command_antigravity_json_ok", EnvelopeAntigravityJSON, gateway.Usage{InputTokens: 2028 + 1024, OutputTokens: 367}},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			r := loadReplay(t, tt.fixture)
			if r.replies[0].Source == "" {
				t.Fatal("an envelope fixture must say where its shape comes from")
			}
			v, err := Complete[verdict](context.Background(), newEnvelopeHTTP(t, tt.envelope, 0, r.send), testRequest())
			if err != nil {
				t.Fatal(err)
			}
			text := envelopeText(t, r.replies[0].Body)
			plain := replyWith(200, "0")
			plain.replies[0].Body = json.RawMessage(text)
			same, err := Complete[verdict](context.Background(), newEnvelopeHTTP(t, EnvelopeText, 0, plain.send), testRequest())
			if err != nil || same != v {
				t.Fatalf("text contract = %+v, %v; envelope = %+v: the text must decode the same", same, err, v)
			}
			if plain.calls[0].Usage != nil {
				t.Error("a call with no envelope carries a usage reader: estimate would not price it at the bound")
			}
			call := r.calls[0]
			if call.Usage == nil || gateway.CallPricing(call) != gateway.PriceCommandReported {
				t.Fatal("an envelope call must carry its usage reader")
			}
			if u, ok := call.Usage(r.replies[0].Body); !ok || u != tt.want {
				t.Errorf("usage = %+v, %v; want %+v", u, ok, tt.want)
			}
		})
	}
}

// envelopeText is the text field of a fixture's envelope.
func envelopeText(t *testing.T, body []byte) string {
	t.Helper()
	var m struct {
		Result   *string `json:"result"`
		Response *string `json:"response"`
	}
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	if m.Result != nil {
		return *m.Result
	}
	return *m.Response
}

// Protection (#561): the envelope never reaches a prompt. A reply whose
// text is invalid is retried with fixed text only: no session id, usage
// or other envelope field goes back to the model.
func TestEnvelopeNeverReachesTheRetryPrompt(t *testing.T) {
	bad := `{"type":"result","subtype":"success","is_error":false,"result":"not json","session_id":"SESSION-CANARY","usage":{"input_tokens":9000,"output_tokens":5,"service_tier":"TIER-CANARY"}}`
	r := replyWith(200, bad)
	r.replies = append(r.replies, loadReplay(t, "command_claude_json_ok").replies...)
	if _, err := Complete[verdict](context.Background(), newEnvelopeHTTP(t, EnvelopeClaudeJSON, 1, r.send), testRequest()); err != nil {
		t.Fatal(err)
	}
	retry := string(r.calls[1].Payload)
	for _, leak := range []string{"SESSION-CANARY", "TIER-CANARY", "session_id", "usage", "not json"} {
		if strings.Contains(retry, leak) {
			t.Errorf("retry prompt holds %q from the envelope", leak)
		}
	}
}

// Only the command contract takes an envelope, and only a known one.
func TestNewHTTPEnvelopeOptions(t *testing.T) {
	send := func(context.Context, gateway.Call) (*gateway.Reply, error) { return nil, nil }
	tests := []struct {
		name string
		o    Options
		ok   bool
	}{
		{"claude", Options{Contract: "command", Endpoint: testCommandEndpoint, Envelope: EnvelopeClaudeJSON}, true},
		{"gemini", Options{Contract: "command", Endpoint: testCommandEndpoint, Envelope: EnvelopeGeminiJSON}, true},
		{"antigravity", Options{Contract: "command", Endpoint: testCommandEndpoint, Envelope: EnvelopeAntigravityJSON}, true},
		{"text", Options{Contract: "command", Endpoint: testCommandEndpoint}, true},
		{"unknown", Options{Contract: "command", Endpoint: testCommandEndpoint, Envelope: "codex-json"}, false},
		{"case variant", Options{Contract: "command", Endpoint: testCommandEndpoint, Envelope: "Claude-JSON"}, false},
		{"http contract", Options{Contract: "openai", Endpoint: "https://api.example/v1", Envelope: EnvelopeClaudeJSON, Structured: StructuredPrompt}, false},
	}
	for _, tt := range tests {
		o := tt.o
		o.Model, o.MaxOutputTokens, o.Send = "m", 1, send
		if o.Structured == "" {
			o.Structured = StructuredPrompt
		}
		_, err := NewHTTP(o)
		if tt.ok != (err == nil) || (err != nil && !errors.Is(err, ErrOptions)) {
			t.Errorf("%s: NewHTTP = %v, want ok %v", tt.name, err, tt.ok)
		}
	}
}

// Acceptance (#561), end to end: a fake CLI prints each fixture's envelope
// through the real gateway. The verdict is the text's, and egress.log's
// result line and the budget carry the CLI's bill, not estimated.
func TestCommandEnvelopeThroughGateway(t *testing.T) {
	tests := []struct {
		fixture  string
		envelope string
		want     int64
	}{
		{"command_claude_json_ok", EnvelopeClaudeJSON, 6457 + 45},
		{"command_gemini_json_ok", EnvelopeGeminiJSON, 7402 + 249},
		{"command_antigravity_json_ok", EnvelopeAntigravityJSON, 3052 + 367},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			reply := t.TempDir() + string(os.PathSeparator) + "stdout.json"
			if err := os.WriteFile(reply, loadReplay(t, tt.fixture).replies[0].Body, 0o600); err != nil {
				t.Fatal(err)
			}
			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			env := map[string]string{fakeCLIEnv: "envelope", fakeReplyEnv: reply, "SystemRoot": os.Getenv("SystemRoot")}
			cmd, err := gateway.NewCommand(gateway.CommandOptions{
				Run: "'" + self + "'", Env: []string{fakeCLIEnv, fakeReplyEnv},
				Getenv: func(k string) string { return env[k] }, Timeout: 20 * time.Second, MaxOutputBytes: 1 << 16,
			})
			if err != nil {
				t.Fatal(err)
			}
			consent, err := gateway.NewConsent(gateway.ConsentOptions{CI: true, Policy: []string{cmd.Endpoint()}})
			if err != nil {
				t.Fatal(err)
			}
			budget, err := gateway.NewBudget(gateway.BudgetOptions{MaxTokens: 1_000_000, MaxCalls: 10})
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			log, err := gateway.OpenEgressLog(dir, consent, budget)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = log.Close() })
			h, err := NewHTTP(Options{
				Contract: "command", Endpoint: cmd.Endpoint(), Model: "fake-cli", Structured: StructuredPrompt,
				MaxOutputTokens: 1024, Envelope: tt.envelope, Send: ThroughCommand(log, cmd),
			})
			if err != nil {
				t.Fatal(err)
			}
			v, err := Complete[verdict](context.Background(), h, testRequest())
			if err != nil || v.Vulnerable || v.Class != "xss" {
				t.Fatalf("Complete = %+v, %v", v, err)
			}
			result := strings.SplitN(strings.TrimSpace(string(runFiles(t, dir)["egress.log"])), "\n", 2)[1]
			var line struct {
				Tokens    gateway.Usage `json:"tokens"`
				Estimated bool          `json:"estimated"`
			}
			if err := json.Unmarshal([]byte(result), &line); err != nil {
				t.Fatal(err)
			}
			if got := int64(line.Tokens.InputTokens + line.Tokens.OutputTokens); got != tt.want || line.Estimated {
				t.Errorf("result line charged %d estimated %v, want %d reported", got, line.Estimated, tt.want)
			}
			if left, _ := budget.Left(); int64(1_000_000-left) != tt.want {
				t.Errorf("budget spent %d, want %d", 1_000_000-left, tt.want)
			}
		})
	}
}
