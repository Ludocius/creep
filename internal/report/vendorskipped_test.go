package report

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// TestVendorSkippedInEveryFormat (ADR 0039, threat model R9): every
// format states how many files and bytes the vendor rule left unread; JSON
// v1 carries it additively, validates and reads back, and a v1 report
// written before ADR 0039 (no field) still reads.
func TestVendorSkippedInEveryFormat(t *testing.T) {
	const text = "vendor: 2 files, 48213 bytes listed without being read (ignored, untracked trees)"
	got := render(t, newTestReport(t, sampleInput(t, false)))
	for ext, want := range map[string]string{
		"md":    text,
		"html":  "<p>" + text + "; each is listed under Not evaluated.</p>",
		"sarif": `"creep/vendor-skipped"`,
		"json":  `"vendor_skipped": {`,
	} {
		if !strings.Contains(string(got[ext]), want) {
			t.Errorf("%s lacks %q", ext, want)
		}
	}
	assertValid(t, loadJSON(t, filepath.Join("..", "..", "docs", "schemas", "report-v1.json")), got["json"])
	back, err := ReadJSON(bytes.NewReader(got["json"]))
	if err != nil || back.Coverage.VendorSkipped == nil || *back.Coverage.VendorSkipped != (VendorSkipped{Files: 2, Bytes: 48213}) {
		t.Fatalf("ReadJSON = %v, %+v", err, back)
	}
	old := bytes.Replace(got["json"], []byte(`,
    "vendor_skipped": {
      "files": 2,
      "bytes": 48213
    }`), nil, 1)
	if bytes.Equal(old, got["json"]) {
		t.Fatal("could not strip vendor_skipped to build a pre-ADR 0039 report")
	}
	if _, err := ReadJSON(bytes.NewReader(old)); err != nil {
		t.Errorf("a v1 report without vendor_skipped no longer reads: %v", err)
	}
}

// TestVendorSkippedCounts: the file count comes from the not-evaluated
// list (vendor and vendor_exceeds_read, a link counting as a file of no
// bytes); no vendor file means no field; negative bytes, or bytes with no
// vendor file, are refused.
func TestVendorSkippedCounts(t *testing.T) {
	vendor := NotEvaluated{Path: "deps/a.js", Reason: SkipVendor}
	bounded := NotEvaluated{Path: "deps/b.js", Reason: SkipVendorExceedsRead}
	other := NotEvaluated{Path: "gen.py", Reason: SkipGenerated}
	tests := []struct {
		name    string
		files   []NotEvaluated
		bytes   int64
		want    *VendorSkipped
		invalid bool
	}{
		{"vendor and bounded", []NotEvaluated{vendor, bounded, other}, 10, &VendorSkipped{Files: 2, Bytes: 10}, false},
		{"a link only", []NotEvaluated{vendor}, 0, &VendorSkipped{Files: 1}, false},
		{"no vendor", []NotEvaluated{other}, 0, nil, false},
		{"bytes without vendor", []NotEvaluated{other}, 1, nil, true},
		{"negative bytes", []NotEvaluated{vendor}, -1, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := vendorSkipped(tt.files, tt.bytes)
			if tt.invalid != errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want invalid %v", err, tt.invalid)
			}
			if (got == nil) != (tt.want == nil) || got != nil && *got != *tt.want {
				t.Errorf("vendorSkipped = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// TestReadJSONRefusesForgedVendorTotals: a planted report whose
// vendor_skipped disagrees with its own not-evaluated list, or holds
// negative bytes, does not read.
func TestReadJSONRefusesForgedVendorTotals(t *testing.T) {
	got := render(t, newTestReport(t, sampleInput(t, false)))["json"]
	for name, forged := range map[string]string{
		"files":          `"files": 1,`,
		"negative bytes": `"files": 2,` + "\n" + `      "bytes": -1`,
	} {
		t.Run(name, func(t *testing.T) {
			old := `"files": 2,`
			if name == "negative bytes" {
				old += "\n" + `      "bytes": 48213`
			}
			data := bytes.Replace(got, []byte(old), []byte(forged), 1)
			if bytes.Equal(data, got) {
				t.Fatal("could not forge the totals")
			}
			if _, err := ReadJSON(bytes.NewReader(data)); !errors.Is(err, ErrInvalid) {
				t.Errorf("ReadJSON = %v, want ErrInvalid", err)
			}
		})
	}
}

// TestVendorSkippedText holds counts only and reads in the singular.
func TestVendorSkippedText(t *testing.T) {
	if got := (&VendorSkipped{Files: 1, Bytes: 7}).Text(); got != "vendor: 1 file, 7 bytes listed without being read (ignored, untracked trees)" {
		t.Errorf("Text = %q", got)
	}
	if got := (*VendorSkipped)(nil).Text(); got != "" {
		t.Errorf("nil Text = %q", got)
	}
}
