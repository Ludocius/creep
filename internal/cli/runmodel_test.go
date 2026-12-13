package cli

import (
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/report"
)

// The run section names a preset or an HTTP model name and nothing from
// model.run, model.env or the endpoint URL (#484).
func TestRunModel(t *testing.T) {
	// Built at run time so no secret-shaped literal is committed.
	secret := strings.Join([]string{"fake", "credential", "0123456789"}, "-")
	tests := []struct {
		name  string
		model config.Model
		cal   calibrate.Calibration
		read  string // the read tier the scan hands over (#570)
		want  report.RunModel
	}{
		{"cached preset", config.Model{Contract: "command", Preset: "claude-code", Run: "claude -p --model x", Env: []string{"ANTHROPIC_API_KEY"}},
			calibrate.Calibration{Result: calibrate.Result{Tier: calibrate.TierL}, Cached: true}, "",
			report.RunModel{Tier: "L", Contract: "command", Model: "claude-code", Calibration: report.CalibrationCached}},
		{"tier L read at tier M's step", config.Model{Contract: "command", Preset: "claude-code"},
			calibrate.Calibration{Result: calibrate.Result{Tier: calibrate.TierL}}, "M",
			report.RunModel{Tier: "L", Contract: "command", Model: "claude-code", Calibration: report.CalibrationMeasured, ReadTier: "M"}},
		{"measured http model", config.Model{Contract: "openai", Endpoint: "https://api.example.com/v1?key=" + secret, Name: "qwen2.5-coder:1.5b"},
			calibrate.Calibration{Result: calibrate.Result{Tier: calibrate.TierS}}, "",
			report.RunModel{Tier: "S", Contract: "openai", Model: "qwen2.5-coder:1.5b", Calibration: report.CalibrationMeasured}},
		{"custom command records no name", config.Model{Contract: "command", Run: "my-llm --token " + secret, Name: "ignored"},
			calibrate.Calibration{Result: calibrate.Result{Tier: calibrate.TierM}}, "",
			report.RunModel{Tier: "M", Contract: "command", Calibration: report.CalibrationMeasured}},
		{"name outside the pattern is dropped", config.Model{Contract: "anthropic", Name: "model --api-key " + secret},
			calibrate.Calibration{Result: calibrate.Result{Tier: calibrate.TierM}, Cached: true}, "",
			report.RunModel{Tier: "M", Contract: "anthropic", Calibration: report.CalibrationCached}},
		{"userinfo name is dropped", config.Model{Contract: "openai", Name: "https://u:" + secret + "@host"},
			calibrate.Calibration{Result: calibrate.Result{Tier: calibrate.TierL}}, "",
			report.RunModel{Tier: "L", Contract: "openai", Calibration: report.CalibrationMeasured}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := runModel(tt.model, tt.cal, tt.read)
			if got != tt.want {
				t.Fatalf("runModel = %+v, want %+v", got, tt.want)
			}
			if strings.Contains(got.Text(), secret) {
				t.Errorf("run model %q carries the secret", got.Text())
			}
			if _, err := report.New(report.Input{Model: got}); err != nil {
				t.Errorf("report.New refuses %+v: %v", got, err)
			}
		})
	}
}
