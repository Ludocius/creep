package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// unchangedEntries is n distinct unchanged files; the first has a hostile
// name.
func unchangedEntries(n int) []NotEvaluated {
	out := make([]NotEvaluated, n)
	for i := range out {
		out[i] = NotEvaluated{Path: fmt.Sprintf("left/out%04d.py", i), Reason: SkipUnchanged}
	}
	if n > 0 {
		out[0].Path = "left/" + hostilePaths[0]
	}
	return out
}

// sarifCounts is the part of a SARIF log that carries not-evaluated files.
type sarifCounts struct {
	Runs []struct {
		Invocations []struct {
			ExecutionSuccessful bool `json:"executionSuccessful"`
			Notifications       []struct {
				Descriptor struct{ ID string } `json:"descriptor"`
				Message    struct{ Text string }
				Locations  []any
			} `json:"toolExecutionNotifications"`
		}
		Properties struct {
			Coverage struct {
				NotEvaluated   []NotEvaluated `json:"not_evaluated"`
				UnchangedFiles int            `json:"unchanged_files"`
			}
		}
	}
}

// TestUnchangedCountedOnce (#828): Markdown, HTML and SARIF hold one
// unchanged line with the count and no unchanged path, the other reasons
// keep their path in every format, the real gaps are counted apart, and
// JSON still lists every file.
func TestUnchangedCountedOnce(t *testing.T) {
	gap := NotEvaluated{Path: "app/cut.py", Reason: SkipSendFailed}
	tree := NotEvaluated{Path: "node_modules", Reason: SkipVendorTree}
	tests := []struct {
		name      string
		others    []NotEvaluated
		unchanged int
		line      string
		sentence  string
	}{
		{"1 of 1,000 files", nil, 999, "unchanged: 999 files outside --changed; only the JSON report lists their paths",
			"999 files left out by design (unchanged 999); do not read this report as covering them."},
		{"one unchanged file", nil, 1, "unchanged: 1 file outside --changed;",
			"1 file left out by design (unchanged 1); do not read"},
		{"a gap and a tree beside them", []NotEvaluated{gap, tree}, 999, "unchanged: 999 files outside --changed;",
			"1 file was not evaluated in full, and 999 files and 1 directory left out by design (vendor_tree 1, unchanged 999); do not read"},
		{"none unchanged", []NotEvaluated{gap}, 0, "", "1 file was not evaluated in full; do not read"},
	}
	sarifSchema := loadJSON(t, filepath.Join("testdata", "sarif-schema-2.1.0.json"))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := sampleInput(t, false)
			in.VendorBytes = 0
			in.NotEvaluated = append(unchangedEntries(tt.unchanged), tt.others...)
			in.ScanIncomplete = CountGaps(tt.others) > 0
			in.Incremental = Incremental{On: true, Listed: 1}
			out := render(t, newTestReport(t, in))
			for _, ext := range []string{"md", "html"} {
				doc := string(out[ext])
				if !strings.Contains(doc, tt.sentence) {
					t.Errorf("%s lacks %q", ext, tt.sentence)
				}
				if want := min(tt.unchanged, 1); strings.Count(doc, "outside --changed") != want || !strings.Contains(doc, tt.line) {
					t.Errorf("%s: want %d count line %q", ext, want, tt.line)
				}
			}
			for _, ext := range []string{"md", "html", "sarif"} {
				if bytes.Contains(out[ext], []byte("left/")) {
					t.Errorf("%s names an unchanged file", ext)
				}
				for _, o := range tt.others {
					if !bytes.Contains(out[ext], []byte(o.Path)) {
						t.Errorf("%s lacks %s (%s)", ext, o.Path, o.Reason)
					}
				}
			}
			if got := bytes.Count(out["json"], []byte(`"reason": "unchanged"`)); got != tt.unchanged {
				t.Errorf("JSON lists %d unchanged files, want %d", got, tt.unchanged)
			}
			assertValid(t, sarifSchema, out["sarif"])
			checkSARIFCounts(t, out["sarif"], tt.others, tt.unchanged, tt.line)
		})
	}
}

func checkSARIFCounts(t *testing.T, data []byte, others []NotEvaluated, unchanged int, line string) {
	t.Helper()
	var log sarifCounts
	if err := json.Unmarshal(data, &log); err != nil {
		t.Fatal(err)
	}
	inv, cov := log.Runs[0].Invocations[0], log.Runs[0].Properties.Coverage
	if inv.ExecutionSuccessful != (CountGaps(others) == 0) {
		t.Errorf("executionSuccessful = %v", inv.ExecutionSuccessful)
	}
	counted, located := 0, 0
	for _, n := range inv.Notifications {
		switch {
		case n.Descriptor.ID == "creep/not-evaluated/unchanged":
			counted++
			if len(n.Locations) != 0 || !strings.Contains(n.Message.Text, line) {
				t.Errorf("unchanged notification = %+v", n)
			}
		case strings.HasPrefix(n.Descriptor.ID, "creep/not-evaluated/"):
			located += len(n.Locations)
		}
	}
	if counted != min(unchanged, 1) || located != len(others) {
		t.Errorf("%d unchanged and %d located notifications, want %d and %d", counted, located, min(unchanged, 1), len(others))
	}
	if cov.NotEvaluated == nil || len(cov.NotEvaluated) != len(others) || cov.UnchangedFiles != unchanged {
		t.Errorf("properties.coverage lists %d and counts %d, want %d and %d", len(cov.NotEvaluated), cov.UnchangedFiles, len(others), unchanged)
	}
}

// TestShownAs (#573): a line points at what the report shows: entries
// listed, or some only counted.
func TestShownAs(t *testing.T) {
	tests := []struct {
		name  string
		files []NotEvaluated
		want  string
	}{
		{"none", nil, "listed"},
		{"no unchanged", []NotEvaluated{{Path: "a.min.js", Reason: SkipMinified}}, "listed"},
		{"unchanged", unchangedEntries(1), "listed or counted"},
	}
	for _, tt := range tests {
		if got := ShownAs(tt.files); got != tt.want {
			t.Errorf("%s: ShownAs = %q, want %q", tt.name, got, tt.want)
		}
	}
}
