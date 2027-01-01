package report

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// TestVendorTreesInEveryFormat (ADR 0043, threat model R9): a directory
// listed vendor_tree is by design, every format says how many such trees
// were listed without being walked and that their files and bytes are not
// counted, the vendor_skipped totals still count only files, the JSON
// validates against the v1 schema and reads back, and the line never
// carries the directory's name.
func TestVendorTreesInEveryFormat(t *testing.T) {
	const hostile = "secret-dir/node_modules"
	tree := NotEvaluated{Path: "web/node_modules", Reason: SkipVendorTree}
	odd := NotEvaluated{Path: hostile, Reason: SkipVendorTree}
	tests := []struct {
		name       string
		trees      []NotEvaluated
		withFiles  bool
		wantLine   string
		wantVendor *VendorSkipped
	}{
		{"trees beside vendor files", []NotEvaluated{tree, odd}, true,
			"vendor trees: 2 directories listed once without being walked", &VendorSkipped{Files: 2, Bytes: 48213}},
		{"one tree and no vendor file", []NotEvaluated{tree}, false,
			"vendor trees: 1 directory listed once without being walked", nil},
	}
	schema := loadJSON(t, filepath.Join("..", "..", "docs", "schemas", "report-v1.json"))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := sampleInput(t, false)
			if !tt.withFiles {
				in.NotEvaluated, in.VendorBytes = withoutReason(in.NotEvaluated, SkipVendor), 0
			}
			in.NotEvaluated = append(in.NotEvaluated, tt.trees...)
			rep := newTestReport(t, in)
			if rep.Run.Incomplete != sampleIncomplete(t) {
				t.Errorf("a vendor_tree entry changed the run's completeness to %v", rep.Run.Incomplete)
			}
			got := render(t, rep)
			for _, ext := range []string{"md", "html", "sarif"} {
				if !strings.Contains(string(got[ext]), tt.wantLine) {
					t.Errorf("%s lacks %q", ext, tt.wantLine)
				}
			}
			wantCount := "not evaluated in full, and " + ByDesignSummary(rep.Coverage.NotEvaluated)
			if !strings.Contains(wantCount, "director") || !strings.Contains(string(got["md"]), wantCount) {
				t.Errorf("Markdown lacks %q, a tree counted as a directory", wantCount)
			}
			if summary := ByDesignSummary(rep.Coverage.NotEvaluated); !strings.Contains(summary, "director") {
				t.Errorf("by-design summary counts a tree as a file: %q", summary)
			}
			if !strings.Contains(string(got["sarif"]), `"creep/vendor-trees"`) || !strings.Contains(string(got["json"]), `"reason": "vendor_tree"`) {
				t.Error("SARIF lacks the vendor-trees note or JSON the vendor_tree reason")
			}
			if line := VendorTreesText(rep.Coverage.NotEvaluated); strings.Contains(line, "node_modules") || strings.Contains(line, "secret") {
				t.Errorf("the vendor trees line prints a repository name: %q", line)
			}
			assertValid(t, schema, got["json"])
			back, err := ReadJSON(bytes.NewReader(got["json"]))
			if err != nil {
				t.Fatalf("ReadJSON: %v", err)
			}
			if v := back.Coverage.VendorSkipped; (v == nil) != (tt.wantVendor == nil) || v != nil && *v != *tt.wantVendor {
				t.Errorf("vendor_skipped = %+v, want %+v", v, tt.wantVendor)
			}
		})
	}
}

// sampleIncomplete is whether the sample report without trees is
// incomplete, so a test can tell a vendor_tree entry changed nothing.
func sampleIncomplete(t *testing.T) bool {
	return newTestReport(t, sampleInput(t, false)).Run.Incomplete
}

func withoutReason(files []NotEvaluated, r SkipReason) []NotEvaluated {
	var out []NotEvaluated
	for _, f := range files {
		if f.Reason != r {
			out = append(out, f)
		}
	}
	return out
}

// TestVendorTreeBytesRefused: a tree's bytes are never counted, so bytes
// with only vendor_tree entries are refused by New, and a planted report
// that counts a tree as a vendor file does not read.
func TestVendorTreeBytesRefused(t *testing.T) {
	tree := NotEvaluated{Path: "node_modules", Reason: SkipVendorTree}
	if _, err := vendorSkipped([]NotEvaluated{tree}, 10); !errors.Is(err, ErrInvalid) {
		t.Errorf("bytes for a tree alone: err = %v, want ErrInvalid", err)
	}
	if got, err := vendorSkipped([]NotEvaluated{tree}, 0); err != nil || got != nil {
		t.Errorf("a tree alone = %+v, %v; want no totals", got, err)
	}
	in := sampleInput(t, false)
	in.NotEvaluated = append(withoutReason(in.NotEvaluated, SkipVendor), tree)
	in.VendorBytes = 0
	data := render(t, newTestReport(t, in))["json"]
	forged := bytes.Replace(data, []byte(`"coverage": {`), []byte(`"coverage": {
    "vendor_skipped": {"files": 1, "bytes": 0},`), 1)
	if bytes.Equal(forged, data) {
		t.Fatal("could not forge the totals")
	}
	if _, err := ReadJSON(bytes.NewReader(forged)); !errors.Is(err, ErrInvalid) {
		t.Errorf("ReadJSON of a tree counted as a file = %v, want ErrInvalid", err)
	}
}

// TestVendorTreesText holds counts only, reads in the singular and says
// nothing when no tree was listed.
func TestVendorTreesText(t *testing.T) {
	tests := []struct {
		name  string
		files []NotEvaluated
		want  string
	}{
		{"none", []NotEvaluated{{Path: "node_modules/a.js", Reason: SkipVendor}}, ""},
		{"one", []NotEvaluated{{Path: "node_modules", Reason: SkipVendorTree}},
			"vendor trees: 1 directory listed once without being walked (ignored, untracked, under a git index that agrees with the working tree); their files and bytes are not counted"},
		{"two among others", []NotEvaluated{{Path: "a", Reason: SkipVendorTree}, {Path: "g.py", Reason: SkipGenerated}, {Path: "b", Reason: SkipVendorTree}},
			"vendor trees: 2 directories listed once without being walked (ignored, untracked, under a git index that agrees with the working tree); their files and bytes are not counted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := VendorTreesText(tt.files); got != tt.want {
				t.Errorf("VendorTreesText = %q, want %q", got, tt.want)
			}
		})
	}
}
