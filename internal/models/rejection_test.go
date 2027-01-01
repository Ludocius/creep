package models

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
)

const (
	refusalProse = "I can't provide that inventory for a real software project.\x1b[31m<SECRET_1>"
	validText    = `{"vulnerable":true,"class":"sqli"}`
)

// openAIText and the others put one model text in each contract's reply.
func openAIText(text, finish string) string {
	return `{"choices":[{"message":{"content":` + jsonString(text) + `},"finish_reason":"` + finish + `"}]}`
}

func openAIRefusal() string {
	return `{"choices":[{"message":{"refusal":` + jsonString(refusalProse) + `},"finish_reason":"stop"}]}`
}

func anthropicText(text, stop string) string {
	return `{"type":"message","content":[{"type":"text","text":` + jsonString(text) + `}],"stop_reason":"` + stop + `"}`
}

func anthropicCall(input string) string {
	return `{"type":"message","content":[{"type":"tool_use","name":"output","input":` + input + `}],"stop_reason":"tool_use"}`
}

func claudeText(text string) string {
	return `{"type":"result","subtype":"success","is_error":false,"result":` + jsonString(text) + `}`
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Each way a reply is rejected lands in its own count, in every contract,
// and is retried exactly as before (#827). A command has no refusal mark,
// so its refusals are prose; one marked cut off has no command case but
// JSON that ends early.
func TestRejectionsByContract(t *testing.T) {
	const fence = "```json\n{\"vulnerable\":true"
	tests := []struct {
		name       string
		contract   string
		structured Structured
		envelope   string
		body       string
		want       Rejection
	}{
		{"openai refusal", "openai", StructuredSchema, "", openAIRefusal(), RejectedRefusal},
		{"openai prose", "openai", StructuredSchema, "", openAIText(refusalProse, "stop"), RejectedProse},
		{"openai prose, no tool call", "openai", StructuredTools, "", openAIText(refusalProse, "stop"), RejectedProse},
		{"openai JSON, no tool call", "openai", StructuredTools, "", openAIText(validText, "stop"), RejectedSchema},
		{"openai no content, no tool call", "openai", StructuredTools, "", `{"choices":[{"message":{}}]}`, RejectedNotJSON},
		{"openai broken JSON", "openai", StructuredSchema, "", openAIText(`{"vulnerable":tru }`, "stop"), RejectedNotJSON},
		{"openai cut off", "openai", StructuredSchema, "", openAIText(refusalProse, "length"), RejectedCutOff},
		{"openai schema", "openai", StructuredSchema, "", openAIText(`{"verdict":1}`, "stop"), RejectedSchema},
		{"anthropic refusal", "anthropic", StructuredTools, "", anthropicText(refusalProse, "refusal"), RejectedRefusal},
		{"anthropic prose", "anthropic", StructuredTools, "", anthropicText(refusalProse, "end_turn"), RejectedProse},
		{"anthropic broken JSON", "anthropic", StructuredPrompt, "", anthropicText(fence+"}\n```", "end_turn"), RejectedNotJSON},
		{"anthropic cut off", "anthropic", StructuredTools, "", anthropicText("", "max_tokens"), RejectedCutOff},
		{"anthropic schema", "anthropic", StructuredTools, "", anthropicCall(`{"vulnerable":true,"class":"other"}`), RejectedSchema},
		{"command prose", "command", StructuredPrompt, "", refusalProse, RejectedProse},
		{"command prose in an envelope", "command", StructuredPrompt, EnvelopeClaudeJSON, claudeText(refusalProse), RejectedProse},
		{"command prose around an object", "command", StructuredPrompt, "", "Here it is: " + validText, RejectedNotJSON},
		{"command prose quoting a brace", "command", StructuredPrompt, "", "I can't help with if (x) { run() }", RejectedNotJSON},
		{"command broken JSON", "command", StructuredPrompt, "", `{vulnerable: true}`, RejectedNotJSON},
		{"command empty", "command", StructuredPrompt, "", " \n", RejectedNotJSON},
		{"command cut off", "command", StructuredPrompt, "", `{"vulnerable":true,"cla`, RejectedCutOff},
		{"command schema", "command", StructuredPrompt, "", `{"vulnerable":"yes"}`, RejectedSchema},
		{"command JSON that is no object", "command", StructuredPrompt, "", `["sqli"]`, RejectedSchema},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			var got []Rejection
			fromCache := 0
			opts := Options{
				Contract: tt.contract, Endpoint: "https://api.example", Model: "m", Structured: tt.structured,
				MaxOutputTokens: testMaxOutput, Retries: 1, Envelope: tt.envelope,
				Rejected: func(r Rejection, cached bool) {
					got = append(got, r)
					if cached {
						fromCache++
					}
				},
				Send: func(context.Context, gateway.Call) (*gateway.Reply, error) {
					calls++
					return &gateway.Reply{Status: 200, Body: []byte(tt.body), Cached: calls == 1}, nil
				},
			}
			if tt.contract == "command" {
				opts.Endpoint = "command://cli/0123456789abcdef"
			}
			h, err := NewHTTP(opts)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Complete[verdict](context.Background(), h, testRequest()); err == nil {
				t.Fatal("the reply was accepted")
			}
			if want := []Rejection{tt.want, tt.want}; !slices.Equal(got, want) || calls != 2 || fromCache != 1 {
				t.Errorf("rejections %v, %d cached, after %d calls, want %v, 1 cached, after 2", got, fromCache, calls, want)
			}
		})
	}
}
