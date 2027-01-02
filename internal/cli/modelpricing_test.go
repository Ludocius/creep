package cli

import (
	"context"
	"testing"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/presets"
)

// Acceptance (#561): a preset whose CLI prints a usage envelope is read
// through it and priced at the usage it reports; any other model CLI (an
// operator's own model.run, a text preset) keeps the #488 bound, and the
// pricing the planner uses agrees with the one estimate reads off each
// call (gateway.CallPricing), so plan and estimate cannot drift.
func TestModelPricing(t *testing.T) {
	tests := []struct {
		name     string
		model    config.Model
		envelope string
		want     gateway.Pricing
	}{
		{"http", config.Model{Contract: "openai"}, models.EnvelopeText, gateway.PriceHTTP},
		{"anthropic", config.Model{Contract: "anthropic", Preset: "claude-code"}, models.EnvelopeClaudeJSON, gateway.PriceHTTP},
		{"claude-code preset", config.Model{Contract: "command", Preset: "claude-code"}, models.EnvelopeClaudeJSON, gateway.PriceCommandReported},
		{"gemini preset", config.Model{Contract: "command", Preset: "gemini"}, models.EnvelopeGeminiJSON, gateway.PriceCommandReported},
		{"antigravity preset", config.Model{Contract: "command", Preset: "antigravity"}, models.EnvelopeAntigravityJSON, gateway.PriceCommandReported},
		{"codex preset prints text", config.Model{Contract: "command", Preset: "codex"}, models.EnvelopeText, gateway.PriceCommandBound},
		{"ollama preset prints text", config.Model{Contract: "command", Preset: "ollama"}, models.EnvelopeText, gateway.PriceCommandBound},
		{"own model.run, even printing JSON", config.Model{Contract: "command", Run: "claude -p --output-format json"}, models.EnvelopeText, gateway.PriceCommandBound},
		{"unknown preset", config.Model{Contract: "command", Preset: "nope"}, models.EnvelopeText, gateway.PriceCommandBound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := commandEnvelope(tt.model); got != tt.envelope && tt.model.Contract == "command" {
				t.Errorf("commandEnvelope = %q, want %q", got, tt.envelope)
			}
			if got := modelPricing(tt.model); got != tt.want {
				t.Fatalf("modelPricing = %d, want %d", got, tt.want)
			}
			if tt.model.Contract != "command" {
				return
			}
			var seen gateway.Call
			send := func(_ context.Context, c gateway.Call) (*gateway.Reply, error) {
				seen = c
				return &gateway.Reply{Status: 200, Body: []byte("{}")}, nil
			}
			h, err := models.NewHTTP(commandModelOptions(tt.model, "command://fake-0123456789abcdef", send))
			if err != nil {
				t.Fatalf("NewHTTP refuses the envelope: %v", err)
			}
			_, _ = models.Complete[struct{}](context.Background(), h, models.Request{Purpose: "reader", Prompt: "p"})
			if got := gateway.CallPricing(seen); got != tt.want {
				t.Errorf("CallPricing of a sent call = %d, want the plan's %d", got, tt.want)
			}
		})
	}
}

// Every embedded preset names an envelope models accepts.
func TestPresetEnvelopesAreKnown(t *testing.T) {
	for _, name := range presets.Names() {
		p, err := presets.Lookup(name)
		if err != nil {
			t.Fatal(err)
		}
		m := config.Model{Contract: "command", Preset: name}
		if _, err := models.NewHTTP(commandModelOptions(m, "command://fake-0123456789abcdef", func(context.Context, gateway.Call) (*gateway.Reply, error) {
			return nil, nil
		})); err != nil {
			t.Errorf("preset %s output %q: %v", name, p.Output, err)
		}
	}
}
