package cli

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/report"
)

// reviewedFields are the report fields both text views were checked against
// (ADR 0009 #809 amendment). A new field fails the test below until someone
// decides whether it weakens a result, prints it in printScanText and
// termview.PrintVerdict if so, and adds it here. NoRequest is
// said by the Markdown and HTML reports (#843): report v1 does not hold it,
// so termview.PrintVerdict cannot, and the scan's text names those reports.
var reviewedFields = map[reflect.Type]string{
	reflect.TypeFor[report.Report]():   "SchemaVersion Tool Run Findings Coverage DataHandling Discovery Verification Incremental Baseline",
	reflect.TypeFor[report.RunInfo]():  "Incomplete Reason UnreliableModel RunModel",
	reflect.TypeFor[report.Finding]():  "ID Class Status Path Line Reason Partial Confidence Evidence SourceLine NoRequest PoC Stability Fingerprint Suppression UnreliableModel FileRole",
	reflect.TypeFor[report.Coverage](): "Classes NotEvaluated Scanners NotLookedFor CalibrationScope VendorSkipped VendorNotProven",
}

// Protection (#809): no report field is added without a decision on what
// the two text views say about it.
func TestTextViewsReviewEveryReportField(t *testing.T) {
	for typ, reviewed := range reviewedFields {
		var have []string
		for i := range typ.NumField() {
			have = append(have, typ.Field(i).Name)
		}
		if want := strings.Fields(reviewed); !slices.Equal(have, want) {
			t.Errorf("%s has fields %v, reviewed %v: decide what printScanText and termview.PrintVerdict say about the difference", typ, have, want)
		}
	}
}
