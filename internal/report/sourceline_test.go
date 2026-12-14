package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// #526: the source line the reader's slice was built from is a number on
// the finding, bounded like line, and only with a sink line.
func TestSourceLineCheck(t *testing.T) {
	tests := []struct {
		name   string
		status Status
		reason string
		line   int
		src    int
		ok     bool
	}{
		{"absent", StatusProbable, "", 12, 0, true},
		{"before the sink", StatusProbable, "", 12, 4, true},
		{"the sink's own line (file-level route)", StatusProbable, "", 12, 12, true},
		{"after the sink (a handler below its sink)", StatusProbable, "", 12, 30, true},
		{"verified", StatusVerified, "", 12, 4, true},
		{"discarded", StatusDiscarded, "", 12, 4, true},
		{"inconclusive", StatusNotEvaluated, ReasonInconclusive, 12, 4, true},
		{"absent on a whole-file finding", StatusProbable, "", 0, 0, true},
		{"absent on an unanswered finding", StatusNotEvaluated, "budget", 12, 0, true},
		{"negative", StatusProbable, "", 12, -1, false},
		{"most negative", StatusProbable, "", 12, -1 << 31, false},
		{"on a whole-file finding", StatusProbable, "", 0, 4, false},
		{"not evaluated for budget", StatusNotEvaluated, "budget", 12, 4, false},
		{"invalid output", StatusNotEvaluated, ReasonInvalidOutput, 12, 4, false},
		{"not evaluated without a reason", StatusNotEvaluated, "", 12, 4, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := Finding{ID: "f1", Class: "sqli", Status: tt.status, Reason: tt.reason, Path: "app/db.py", Line: tt.line, SourceLine: tt.src}
			_, err := New(Input{Findings: []Finding{f}})
			if tt.ok != (err == nil) {
				t.Fatalf("New = %v, want ok %v", err, tt.ok)
			}
			if !tt.ok && !errors.Is(err, ErrInvalid) {
				t.Fatalf("New = %v, want ErrInvalid", err)
			}
		})
	}
}

// A hand-edited or planted report.json cannot put text, markup, terminal
// escapes or an out-of-range number in source_line: `creep why` reads it
// only through ReadJSON, which refuses each.
func TestReadJSONRefusesPlantedSourceLine(t *testing.T) {
	text := sampleJSON(t)
	const field = `"source_line": 4`
	if !strings.Contains(text, field) {
		t.Fatalf("sample report lacks %s", field)
	}
	tests := []struct {
		name  string
		value string
	}{
		{"negative", `-1`},
		{"fraction", `4.5`},
		{"terminal escape", `"\u001b[2J"`},
		{"markup", `"<script>alert(1)</script>"`},
		{"secret-shaped text", `"AKIAIOSFODNN7EXAMPLE"`},
		{"numeric string", `"4"`},
		{"overflows int64", `99999999999999999999`},
		{"array", `[4]`},
		{"null-like object", `{}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := strings.Replace(text, field, `"source_line": `+tt.value, 1)
			if _, err := ReadJSON(strings.NewReader(in)); !errors.Is(err, ErrInvalid) {
				t.Fatalf("ReadJSON = %v, want ErrInvalid", err)
			}
		})
	}
	// A source line on a whole-file finding, or on one the reader never
	// answered, is refused too: no slice was read there. f1 carries no
	// stability here, so only the source line check can refuse these, and
	// the error must name it.
	plain := plainSampleJSON(t)
	tests2 := []struct {
		name, in, want string
	}{
		{"whole-file finding", strings.Replace(plain, `"line": 12,`, `"line": 0,`, 1), "without a sink line"},
		{"not evaluated", strings.Replace(plain, `"status": "verified"`, `"status": "not_evaluated"`, 1), "the reader did not answer"},
		{"budget", strings.Replace(plain, `"status": "verified"`, `"status": "not_evaluated", "reason": "budget"`, 1), "the reader did not answer"},
		{"invalid output", strings.Replace(plain, `"status": "verified"`, `"status": "not_evaluated", "reason": "invalid_output"`, 1), "the reader did not answer"},
	}
	for _, tt := range tests2 {
		t.Run(tt.name, func(t *testing.T) {
			if tt.in == plain {
				t.Fatal("test input was not changed")
			}
			_, err := ReadJSON(strings.NewReader(tt.in))
			if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "source line") || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("ReadJSON = %v, want ErrInvalid naming the source line and %q", err, tt.want)
			}
		})
	}
	// The unchanged input reads, so each refusal above is the edit's.
	if _, err := ReadJSON(strings.NewReader(plain)); err != nil {
		t.Fatalf("ReadJSON(plain sample) = %v", err)
	}
}

// plainSampleJSON is sampleJSON with no stability on f1, so no other
// finding check can refuse an edit of f1's status.
func plainSampleJSON(t *testing.T) string {
	t.Helper()
	in := sampleInput(t, false)
	for i := range in.Findings {
		if in.Findings[i].ID == "f1" {
			in.Findings[i].Stability = nil
		}
	}
	var b bytes.Buffer
	if err := WriteJSON(&b, newTestReport(t, in)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), `"id": "f1",`) && !strings.Contains(b.String(), `"source_line": 4`) {
		t.Fatal("plain sample lost f1's source line")
	}
	return b.String()
}

// A report written before #526 has no source_line and still reads, with
// none; a new one writes the key only when set, and it reads back.
func TestSourceLineRoundTrip(t *testing.T) {
	text := sampleJSON(t)
	old := strings.Replace(text, "\n      \"source_line\": 4,", "", 1)
	if old == text {
		t.Fatal("could not strip source_line from the sample report")
	}
	tests := []struct {
		name string
		in   string
		want int
	}{
		{"new report", text, 4},
		{"report from before #526", old, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := ReadJSON(strings.NewReader(tt.in))
			if err != nil {
				t.Fatal(err)
			}
			f, ok := r.Finding("f1")
			if !ok || f.SourceLine != tt.want {
				t.Fatalf("Finding(f1).SourceLine = %d (found %v), want %d", f.SourceLine, ok, tt.want)
			}
		})
	}
	// Only f1 carries one; no other finding writes the key.
	if n := strings.Count(text, `"source_line"`); n != 1 {
		t.Errorf("source_line written %d times, want 1", n)
	}
}

// The schema publishes the field as a positive integer, so a consumer that
// validates refuses text in it.
func TestSourceLineSchema(t *testing.T) {
	schema := loadJSON(t, filepath.Join("..", "..", "docs", "schemas", "report-v1.json"))
	finding := schema.(map[string]any)["definitions"].(map[string]any)["finding"]
	tests := []struct {
		name  string
		value string
		ok    bool
	}{
		{"line", `4`, true},
		{"zero", `0`, false},
		{"negative", `-1`, false},
		{"text", `"if user:"`, false},
		{"fraction", `4.5`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw := `{"id":"f1","class":"sqli","status":"probable","path":"a.py","line":12,"source_line":` + tt.value + `}`
			var doc any
			if err := json.Unmarshal([]byte(raw), &doc); err != nil {
				t.Fatal(err)
			}
			errs := validateSchemaAt(schema.(map[string]any), finding, doc)
			if (len(errs) == 0) != tt.ok {
				t.Errorf("errors %v, want ok %v", errs, tt.ok)
			}
		})
	}
}

// sampleJSON is the sample report as WriteJSON writes it; f1 has source
// line 4.
func sampleJSON(t *testing.T) string {
	t.Helper()
	var b bytes.Buffer
	if err := WriteJSON(&b, newTestReport(t, sampleInput(t, false))); err != nil {
		t.Fatal(err)
	}
	return b.String()
}
