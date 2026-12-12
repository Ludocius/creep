package report

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// #479: a sink skipped for budget says why it came last. Its file role is
// in Markdown and HTML notes and in JSON v1, additively, validates
// against the schema and reads back; a production finding has none.
func TestFileRoleInFormats(t *testing.T) {
	in := sampleInput(t, false)
	clean := render(t, newTestReport(t, in))
	if strings.Contains(string(clean["json"]), "file_role") {
		t.Errorf("json names file_role with no role set:\n%s", clean["json"])
	}
	for i := range in.Findings {
		in.Findings[i].FileRole = "test"
	}
	got := render(t, newTestReport(t, in))
	for ext, want := range map[string]string{
		"md":   "`test file`",
		"html": "test file",
		"json": `"file_role": "test"`,
	} {
		if !strings.Contains(string(got[ext]), want) {
			t.Errorf("%s lacks %q:\n%s", ext, want, got[ext])
		}
	}
	assertValid(t, loadJSON(t, filepath.Join("..", "..", "docs", "schemas", "report-v1.json")), got["json"])
	back, err := ReadJSON(bytes.NewReader(got["json"]))
	if err != nil || back.Findings[0].FileRole != "test" {
		t.Fatalf("ReadJSON = %v, role %q", err, back.Findings[0].FileRole)
	}
}

// A role outside the closed set is refused, so a hostile or hand-edited
// report cannot put text in the field.
func TestFileRoleRefusesUnknown(t *testing.T) {
	for _, role := range []string{"production", "Test", "test file", "<script>", "test\n"} {
		f := Finding{ID: "sink-1", Class: "sqli", Status: StatusNotEvaluated, Path: "a.go", Line: 1, Reason: "budget", FileRole: role}
		if err := checkFinding(f, map[string]bool{}); !errors.Is(err, ErrInvalid) {
			t.Errorf("role %q: err = %v, want ErrInvalid", role, err)
		}
	}
	for _, role := range []string{"", "test", "build", "generated"} {
		f := Finding{ID: "sink-1", Class: "sqli", Status: StatusNotEvaluated, Path: "a.go", Line: 1, FileRole: role}
		if err := checkFinding(f, map[string]bool{}); err != nil {
			t.Errorf("role %q refused: %v", role, err)
		}
	}
}
