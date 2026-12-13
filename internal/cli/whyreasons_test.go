package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/Ludocius/creep/internal/reader"
	"github.com/Ludocius/creep/internal/report"
)

// findingReasons are the reason IDs scan writes on a finding, by constant
// name: every reason* constant of this package and every reader.SkipReason
// (TestWhyCauseCoversScanReasons finds them in the source), plus the report
// constants evalFailure and applySignal write.
var findingReasons = map[string]string{
	"reasonDeadline": reasonDeadline, "reasonLowRisk": reasonLowRisk, "reasonStepCap": reasonStepCap,
	"reasonPlanBudget": reasonPlanBudget, "reasonPlannerRejected": reasonPlannerRejected,
	"reasonUnmappedKind": reasonUnmappedKind, "reasonUnmappedClass": reasonUnmappedClass,
	"reasonNotEvaluated": reasonNotEvaluated,
	"SkipFileNotScanned": string(reader.SkipFileNotScanned), "SkipRunFull": string(reader.SkipRunFull),
	"SkipLineRange": string(reader.SkipLineRange), "SkipLinesShifted": string(reader.SkipLinesShifted),
	"SkipHintRefused":           string(reader.SkipHintRefused),
	"report.ReasonInconclusive": report.ReasonInconclusive, "report.ReasonInvalidOutput": report.ReasonInvalidOutput,
	"report.SkipBudget": string(report.SkipBudget), "report.SkipRunFull": string(report.SkipRunFull),
	"report.SkipSendFailed": string(report.SkipSendFailed),
}

// notFindingReasons are reason* constants that name a run or a class's
// coverage, never a finding, so they need no cause.
var notFindingReasons = map[string]bool{
	"reasonPartialSlice":  true, // a class's coverage (coverage.go)
	"reasonScannerFailed": true, // the run's incomplete reason (scanout.go)
}

// Regression (#523): a reason constant added to this package, or a new
// reader.SkipReason, without a cause fails here, so why never says "not
// named" for a reason this version wrote. The constants are read from the
// source, not listed by hand.
func TestWhyCauseCoversScanReasons(t *testing.T) {
	found := constNames(t, ".", func(name, _ string) bool { return isReasonName(name) })
	found = append(found, constNames(t, filepath.Join("..", "reader"), func(_, typ string) bool { return typ == "SkipReason" })...)
	if len(found) < len(findingReasons)-5 {
		t.Fatalf("found only %d reason constants %v; the source scan is broken", len(found), found)
	}
	for _, name := range found {
		if _, ok := findingReasons[name]; !ok && !notFindingReasons[name] {
			t.Errorf("reason constant %s is in neither findingReasons nor notFindingReasons; list it and give it a cause in whyCauses", name)
		}
	}
	for name, r := range findingReasons {
		if _, ok := whyCauses[r]; !ok {
			t.Errorf("reason %s (%q) has no cause in whyCauses", name, r)
		}
		if !report.ValidID(r) {
			t.Errorf("reason %s (%q) is not an ID", name, r)
		}
	}
}

// isReasonName matches reasonX..., the naming of this package's reasons.
func isReasonName(name string) bool {
	rest, ok := strings.CutPrefix(name, "reason")
	if !ok || rest == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(rest)
	return unicode.IsUpper(r)
}

// constNames returns the constants in dir's non-test Go files that keep
// accepts, given each name and its declared type ("" when untyped).
func constNames(t *testing.T, dir string, keep func(name, typ string) bool) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	fset := token.NewFileSet()
	for _, p := range paths {
		if strings.HasSuffix(p, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, fileConstNames(f, keep)...)
	}
	return out
}

func fileConstNames(f *ast.File, keep func(name, typ string) bool) []string {
	var out []string
	for _, decl := range f.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			typ := ""
			if id, ok := vs.Type.(*ast.Ident); ok {
				typ = id.Name
			}
			for _, n := range vs.Names {
				if keep(n.Name, typ) {
					out = append(out, n.Name)
				}
			}
		}
	}
	return out
}
