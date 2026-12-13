package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

var fullRunModel = RunModel{Tier: "L", Contract: "command", Model: "claude-code", Calibration: CalibrationCached}

// New and ReadJSON accept only the closed sets and the bounded name, so a
// report never carries a command line, a URL or markup in the run section.
func TestRunModelCheck(t *testing.T) {
	tests := []struct {
		name string
		m    RunModel
		ok   bool
	}{
		{"empty is unknown, not an error", RunModel{}, true},
		{"full", fullRunModel, true},
		{"http model name with dots and colon", RunModel{Contract: "openai", Model: "qwen2.5-coder:1.5b"}, true},
		{"model path", RunModel{Model: "models/gemini-pro"}, true},
		{"name at 128 bytes", RunModel{Model: strings.Repeat("a", 128)}, true},
		{"name over 128 bytes", RunModel{Model: strings.Repeat("a", 129)}, false},
		{"lowercase tier", RunModel{Tier: "l"}, false},
		{"unknown tier", RunModel{Tier: "XL"}, false},
		{"unknown contract", RunModel{Contract: "grpc"}, false},
		{"unknown calibration", RunModel{Calibration: "forced"}, false},
		{"command line", RunModel{Model: "claude -p --api-key x"}, false},
		{"env assignment", RunModel{Model: "KEY=secret"}, false},
		{"url with userinfo", RunModel{Model: "https://u:" + "p@host/v1"}, false},
		{"markup", RunModel{Model: "<script>"}, false},
		{"backtick", RunModel{Model: "a`b"}, false},
		{"newline", RunModel{Model: "a\nb"}, false},
		{"leading dash, a flag", RunModel{Model: "-p"}, false},
		{"non-ASCII", RunModel{Model: "modèle"}, false},
		// read_tier (#570): only below tier, never without one.
		{"L read at M", RunModel{Tier: "L", ReadTier: "M"}, true},
		{"L read at S", RunModel{Tier: "L", ReadTier: "S"}, true},
		{"M read at S", RunModel{Tier: "M", ReadTier: "S"}, true},
		{"read tier equal to tier", RunModel{Tier: "L", ReadTier: "L"}, false},
		{"read tier above tier", RunModel{Tier: "M", ReadTier: "L"}, false},
		{"read tier above tier S", RunModel{Tier: "S", ReadTier: "M"}, false},
		{"read tier without tier", RunModel{ReadTier: "M"}, false},
		{"unknown read tier", RunModel{Tier: "L", ReadTier: "XL"}, false},
		{"lowercase read tier", RunModel{Tier: "L", ReadTier: "m"}, false},
		{"markup read tier", RunModel{Tier: "L", ReadTier: "<b>"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(Input{Run: completeRun, Model: tt.m})
			if (err == nil) != tt.ok {
				t.Fatalf("New: err %v, want ok %v", err, tt.ok)
			}
			if err != nil && !errors.Is(err, ErrInvalid) {
				t.Errorf("New: %v does not wrap ErrInvalid", err)
			}
			if !tt.ok {
				checkReadRefuses(t, tt.m)
			}
		})
	}
}

// checkReadRefuses plants m in a valid report and expects ReadJSON to
// refuse it, so `creep why` never passes on an edited run section.
func checkReadRefuses(t *testing.T, m RunModel) {
	t.Helper()
	rep := newTestReport(t, Input{Run: completeRun})
	rep.Run.RunModel = m
	var b bytes.Buffer
	if err := WriteJSON(&b, rep); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadJSON(&b); !errors.Is(err, ErrInvalid) {
		t.Errorf("ReadJSON: err %v, want ErrInvalid", err)
	}
}

// The run section survives WriteJSON and ReadJSON; read_tier is written
// only when set (#570), so a run at its own tier's step has no key.
func TestRunModelRoundTrip(t *testing.T) {
	shallow := fullRunModel
	shallow.ReadTier = "M"
	tests := []struct {
		name string
		m    RunModel
		want map[string]any
	}{
		{"own step", fullRunModel, map[string]any{"incomplete": false, "tier": "L", "contract": "command", "model": "claude-code", "calibration": "cached"}},
		{"read at tier M", shallow, map[string]any{"incomplete": false, "tier": "L", "contract": "command", "model": "claude-code", "calibration": "cached", "read_tier": "M"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b bytes.Buffer
			if err := WriteJSON(&b, newTestReport(t, Input{Run: completeRun, Model: tt.m})); err != nil {
				t.Fatal(err)
			}
			var raw struct {
				Run map[string]any `json:"run"`
			}
			if err := json.Unmarshal(b.Bytes(), &raw); err != nil {
				t.Fatal(err)
			}
			if len(raw.Run) != len(tt.want) {
				t.Errorf("run = %v, want %v", raw.Run, tt.want)
			}
			for k, v := range tt.want {
				if raw.Run[k] != v {
					t.Errorf("run.%s = %v, want %v", k, raw.Run[k], v)
				}
			}
			got, err := ReadJSON(&b)
			if err != nil {
				t.Fatal(err)
			}
			if got.Run.RunModel != tt.m {
				t.Errorf("read back %+v, want %+v", got.Run.RunModel, tt.m)
			}
		})
	}
}

// Every format states the same model, tier and calibration source; a run
// with none of them says nothing about the model.
func TestRunModelInEveryFormat(t *testing.T) {
	tests := []struct {
		name string
		m    RunModel
		want map[string][]string
	}{
		{"cached preset", fullRunModel, map[string][]string{
			"md":    {"Model: `claude-code`, contract `command`, tier `L`, calibration from cache."},
			"html":  {"Model: claude-code, contract command, tier L, calibration from cache."},
			"sarif": {`"tier": "L"`, `"contract": "command"`, `"model": "claude-code"`, `"calibration": "cached"`},
		}},
		{"measured, no name", RunModel{Tier: "S", Contract: "command", Calibration: CalibrationMeasured}, map[string][]string{
			"md":    {"Model: contract `command`, tier `S`, calibration measured in this run."},
			"sarif": {`"calibration": "measured"`},
		}},
		{"tier L read at tier M (#570)", RunModel{Tier: "L", Contract: "command", Model: "claude-code", Calibration: CalibrationCached, ReadTier: "M"}, map[string][]string{
			"md":    {"Model: `claude-code`, contract `command`, tier `L`, read with tier `M`'s prompt and slice, calibration from cache."},
			"html":  {"Model: claude-code, contract command, tier L, read with tier M&#39;s prompt and slice, calibration from cache."},
			"sarif": {`"tier": "L"`, `"read_tier": "M"`},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := renderAll(t, newTestReport(t, Input{Run: completeRun, Model: tt.m}))
			for format, wants := range tt.want {
				for _, w := range wants {
					if !strings.Contains(out[format], w) {
						t.Errorf("%s lacks %q", format, w)
					}
				}
			}
		})
	}
	out := renderAll(t, newTestReport(t, Input{Run: completeRun}))
	for format, text := range out {
		if strings.Contains(text, "Model:") || strings.Contains(text, `"calibration"`) {
			t.Errorf("%s states a model for a run with none", format)
		}
	}
	// A run at its own tier's step states no read tier in any format.
	for format, text := range renderAll(t, newTestReport(t, Input{Run: completeRun, Model: fullRunModel})) {
		if strings.Contains(text, "read_tier") || strings.Contains(text, "read with tier") {
			t.Errorf("%s states a read tier for a run at its own step", format)
		}
	}
}

func renderAll(t *testing.T, rep *Report) map[string]string {
	t.Helper()
	out := map[string]string{}
	for format, write := range map[string]func(*bytes.Buffer, *Report) error{
		"md":    func(b *bytes.Buffer, r *Report) error { return WriteMarkdown(b, r) },
		"html":  func(b *bytes.Buffer, r *Report) error { return WriteHTML(b, r) },
		"sarif": func(b *bytes.Buffer, r *Report) error { return WriteSARIF(b, r) },
	} {
		var b bytes.Buffer
		if err := write(&b, rep); err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		out[format] = b.String()
	}
	return out
}

// The published schema's name pattern is the one New enforces, and it
// refuses the values New refuses.
func TestRunModelSchema(t *testing.T) {
	schema := loadJSON(t, filepath.Join("..", "..", "docs", "schemas", "report-v1.json"))
	run := schema.(map[string]any)["properties"].(map[string]any)["run"].(map[string]any)["properties"].(map[string]any)
	if got := run["model"].(map[string]any)["pattern"]; got != modelNamePattern.String() {
		t.Errorf("schema model pattern %v, want %s", got, modelNamePattern.String())
	}
	tests := []struct {
		name string
		run  string
		ok   bool
	}{
		{"full", `{"incomplete":false,"tier":"M","contract":"openai","model":"gpt-4o","calibration":"measured"}`, true},
		{"none", `{"incomplete":false}`, true},
		{"bad tier", `{"incomplete":false,"tier":"XL"}`, false},
		{"bad contract", `{"incomplete":false,"contract":"grpc"}`, false},
		{"command line as model", `{"incomplete":false,"model":"claude -p"}`, false},
		{"bad calibration", `{"incomplete":false,"calibration":"forced"}`, false},
		{"model not a string", `{"incomplete":false,"model":1}`, false},
		{"read tier", `{"incomplete":false,"tier":"L","read_tier":"M"}`, true},
		{"bad read tier", `{"incomplete":false,"tier":"L","read_tier":"XL"}`, false},
		{"read tier not a string", `{"incomplete":false,"tier":"L","read_tier":2}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var doc any
			if err := json.Unmarshal([]byte(tt.run), &doc); err != nil {
				t.Fatal(err)
			}
			errs := validateSchemaAt(schema.(map[string]any), schema.(map[string]any)["properties"].(map[string]any)["run"], doc)
			if (len(errs) == 0) != tt.ok {
				t.Errorf("errors %v, want ok %v", errs, tt.ok)
			}
		})
	}
}
