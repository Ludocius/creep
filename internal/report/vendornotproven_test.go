package report

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
)

// TestVendorNotProvenInEveryFormat (ADR 0039, v0.6 auditor review): when
// the ignore patterns pass a cap, every format says no tree was proven
// vendor and names the cap, so the operator knows why installs were read;
// JSON v1 carries it additively, validates and reads back. A run under
// every cap says nothing.
func TestVendorNotProvenInEveryFormat(t *testing.T) {
	const text = "warning: no tree proven vendor, every file read: the .gitignore patterns hold too many wildcard pattern bytes, or too many ignore files hold wildcards (ignore_wildcard_bytes)"
	in := sampleInput(t, false)
	in.VendorNotProven = VendorCapWildcardUnits
	got := render(t, newTestReport(t, in))
	for ext, want := range map[string]string{
		"md":    "**" + text + "**",
		"html":  "<strong>" + text + "</strong>",
		"sarif": `"creep/vendor-not-proven"`,
		"json":  `"vendor_not_proven": "ignore_wildcard_bytes"`,
	} {
		if !strings.Contains(string(got[ext]), want) {
			t.Errorf("%s lacks %q", ext, want)
		}
	}
	assertValid(t, loadJSON(t, filepath.Join("..", "..", "docs", "schemas", "report-v1.json")), got["json"])
	back, err := ReadJSON(bytes.NewReader(got["json"]))
	if err != nil || back.Coverage.VendorNotProven != VendorCapWildcardUnits {
		t.Fatalf("ReadJSON = %v, %+v", err, back)
	}
	for v := range vendorCapText {
		in.VendorNotProven = v
		assertValid(t, loadJSON(t, filepath.Join("..", "..", "docs", "schemas", "report-v1.json")), render(t, newTestReport(t, in))["json"])
	}
	for ext, out := range render(t, newTestReport(t, sampleInput(t, false))) {
		if bytes.Contains(out, []byte("vendor-not-proven")) || bytes.Contains(out, []byte("no tree proven vendor")) {
			t.Errorf("%s warns with no cap passed", ext)
		}
	}
}

// TestVendorNotProvenRefusesUnknownCap: New and ReadJSON refuse a cap this
// build does not name, so a planted report cannot print other text.
func TestVendorNotProvenRefusesUnknownCap(t *testing.T) {
	in := sampleInput(t, false)
	in.VendorNotProven = "no_such_cap"
	if _, err := New(in); !errors.Is(err, ErrInvalid) {
		t.Errorf("New = %v, want ErrInvalid", err)
	}
	in.VendorNotProven = VendorCapRules
	data := render(t, newTestReport(t, in))["json"]
	forged := bytes.Replace(data, []byte(`"ignore_rules"`), []byte(`"see https://example.invalid"`), 1)
	if _, err := ReadJSON(bytes.NewReader(forged)); !errors.Is(err, ErrInvalid) {
		t.Errorf("ReadJSON = %v, want ErrInvalid", err)
	}
	for v := range vendorCapText {
		if !strings.Contains(v.Text(), string(v)) {
			t.Errorf("%s: text %q does not name the cap", v, v.Text())
		}
	}
}
