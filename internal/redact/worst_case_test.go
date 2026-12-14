package redact

import (
	"slices"
	"strings"
	"testing"
)

// gateLines open the context gate of every patternDetector (#609): a URL
// with "://", a password key, an AWS access key id, a credential subscript,
// a comparison, a credential lookup, a concatenation, an escaped quote, a
// heredoc, an auth scheme after a quote (#627), a concatenation
// continued on the next line, and encoded separators, which run the
// URL-shaped rules again on the decoded text (encodedRules). Without them
// the worst case on MaxFileBytes measured the vendored rules only.
func gateLines() string {
	return strings.Join([]string{
		`dsn = "postgres://user:pw@db.example"`,
		`password = "a\"b"`,
		`id = "AKIA` + strings.Repeat("Q", 16) + `"`,
		`auth["api_token"] = "a" + "b"`,
		`if token == other {`,
		`key = os.getenv("API_TOKEN")`,
		`body = <<EOF`,
		`header = "Bearer abc"`,
		`token = "a" +`,
		`    "b"`,
		`url = "https:\/\/x%2Fy&#x2F;z"`,
	}, "\n") + "\n"
}

// worstCaseHead wakes every rule (keywordLines) and opens every detector
// gate (gateLines).
func worstCaseHead(tb testing.TB) string {
	return keywordLines(tb) + gateLines()
}

// worstCaseFiles are the inputs of BenchmarkFileEveryKeyword: a file at the
// cap that wakes every rule and opens every gate, padded with word runs,
// in short lines and in the alternating long lines of #102, each also
// with a format character, which takes both passes of withoutFormat (#70).
func worstCaseFiles(tb testing.TB) map[string]string {
	head := worstCaseHead(tb)
	short := head + wordLines(MaxFileBytes-len(head), 100)
	long := head + wordLines(MaxFileBytes-len(head), 1000, 21379)
	return map[string]string{
		"short lines":              short,
		"long lines":               long,
		"short lines, format char": withFormatChar(short),
		"long lines, format char":  withFormatChar(long),
	}
}

// closedGates returns the gated detectors text does not wake, named by
// label and gate.
func closedGates(text string) []string {
	var closed []string
	for _, d := range slices.Concat(patternDetectorLists...) {
		if !d.applies(text) {
			closed = append(closed, d.label+" "+d.when.String())
		}
	}
	return closed
}

// The documented worst case must run every detector, or the figure on
// MaxFileBytes understates it (#609). The detectors are those gated()
// chooses from (patternDetectorLists), so a new detector, gate or list is
// covered without editing this test, and so are gated()'s other two gates:
// every rule's keywords and the URL-shaped rules' encoded separators. The
// keyword lines alone show the check has teeth.
func TestWorstCaseOpensEveryGate(t *testing.T) {
	t.Parallel()
	r := newRedactor(t)
	cases := map[string]struct {
		text     string
		wantOpen bool
	}{
		"keyword lines alone": {text: keywordLines(t), wantOpen: false},
		"gate lines alone":    {text: gateLines(), wantOpen: true},
	}
	for name, text := range worstCaseFiles(t) {
		cases["benchmark "+name] = struct {
			text     string
			wantOpen bool
		}{text: text, wantOpen: true}
	}
	total := len(slices.Concat(patternDetectorLists...))
	urlShaped := 0
	for _, rule := range r.rules {
		if rule.urlShaped {
			urlShaped++
		}
	}
	for name, tc := range cases {
		closed := closedGates(tc.text)
		if !tc.wantOpen {
			if len(closed) == 0 {
				t.Errorf("%s: opens every gate, so it cannot show a closed one", name)
			}
			continue
		}
		if len(closed) > 0 {
			t.Errorf("%s: closed gates %q", name, closed)
		}
		set := r.gated(tc.text)
		if got := len(set.patterns); got != total {
			t.Errorf("%s: gated() runs %d pattern detectors, want all %d", name, got, total)
		}
		if name == "gate lines alone" {
			continue
		}
		if len(set.rules) != len(r.rules) {
			t.Errorf("%s: wakes %d of %d rules", name, len(set.rules), len(r.rules))
		}
		if len(set.encoded) != urlShaped {
			t.Errorf("%s: wakes %d of %d URL-shaped rules on encoded separators", name, len(set.encoded), urlShaped)
		}
	}
}
