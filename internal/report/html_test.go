package report

import (
	"bytes"
	"errors"
	"html"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// hostileHTML are strings a scanned repository, a model or egress.log can
// put in a report. Each must reach the HTML page as text, never as markup.
var hostileHTML = []string{
	`<script>alert(1)</script>.py`,
	`x"><img src=x onerror=alert(1)>.py`,
	`'onmouseover='alert(1)'.py`,
	`javascript:alert(document.cookie)`,
	`<a href="javascript:alert(1)">click</a>`,
	`</code></td></tr></table><iframe src=//evil.example>`,
	`<style>body{background:url(//evil.example)}</style>`,
	"nul\x00byte.py",
	"bidi" + string(rune(0x202e)) + "gnp.exe",
	"<!--\x1b[31m-->",
}

// allowedTag is every tag the page template writes; anything else in the
// output is markup that came from a value.
var allowedTag = regexp.MustCompile(`^<(!DOCTYPE html|html lang="en"|/?(html|head|title|style|body|h1|h2|p|strong|section|table|thead|tbody|tr|th|td|code|ul|li)|` +
	`p class="alert"|meta charset="utf-8"|meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"|` +
	`meta name="referrer" content="no-referrer"|meta name="viewport" content="width=device-width, initial-scale=1")>$`)

var anyTag = regexp.MustCompile(`<[^>]*>`)

// hostileReport puts s in every field of the report that holds text from
// outside creep. It is built directly, not through New, so the renderer is
// tested on values no check stopped.
func hostileReport(s string) *Report {
	f := Finding{ID: s, Class: s, Status: StatusProbable, Path: s, Line: 3, Reason: s,
		Suppression: &Suppression{Kind: SuppressionKind(s), Expires: s, Reason: s}}
	return &Report{
		Tool:     Tool{Name: s, Version: s, Commit: s},
		Run:      RunInfo{Incomplete: true, Reason: s},
		Findings: []Finding{f},
		Baseline: BaselineUse{On: true},
		Coverage: Coverage{
			Classes:      []ClassCoverage{{Class: s, Status: ClassStatus(s)}},
			NotEvaluated: []NotEvaluated{{Path: s, Reason: SkipReason(s)}},
			Scanners:     []ScannerCoverage{{Name: s, Status: ScannerStatus(s), Classes: []string{s}}},
		},
		Discovery:    Discovery{Inventory: []InventoryCount{{Kind: s, ID: s, Files: 1}}},
		DataHandling: DataHandling{Requests: 1, Endpoints: []EndpointUsage{{Endpoint: s, Models: []string{s}, Outcomes: map[string]int64{s: 1}}}, Redactions: map[string]int64{s: 1}},
	}
}

func TestHTMLEscapesHostileValues(t *testing.T) {
	for _, s := range hostileHTML {
		t.Run(s, func(t *testing.T) {
			var b bytes.Buffer
			if err := WriteHTML(&b, hostileReport(s)); err != nil {
				t.Fatal(err)
			}
			out := b.String()
			for _, tag := range anyTag.FindAllString(out, -1) {
				if !allowedTag.MatchString(tag) {
					t.Errorf("markup from a value: %q", tag)
				}
			}
			if strings.ContainsAny(out, "\x00\x1b"+string(rune(0x202e))) {
				t.Error("a NUL, ESC or bidi override reached the page raw")
			}
			if want := html.EscapeString(visibleHTML(s)); !strings.Contains(out, want) {
				t.Errorf("value not shown as escaped text %q", want)
			}
		})
	}
}

// TestHTMLSelfContained: the page names no URL, so opening it makes no
// network call (invariant 5), and the CSP forbids every source but inline CSS.
func TestHTMLSelfContained(t *testing.T) {
	for _, incomplete := range []bool{false, true} {
		var b bytes.Buffer
		if err := WriteHTML(&b, newTestReport(t, sampleInput(t, incomplete))); err != nil {
			t.Fatal(err)
		}
		out := b.String()
		for _, banned := range []string{"<script", "<link", "<img", "<iframe", "src=", "href=", "url(", "@import", "//evil"} {
			if strings.Contains(strings.ToLower(out), banned) {
				t.Errorf("page holds %q", banned)
			}
		}
		if !strings.Contains(out, `content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"`) {
			t.Error("page lacks the CSP meta")
		}
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestHTMLWriteError(t *testing.T) {
	err := WriteHTML(failingWriter{}, newTestReport(t, Input{}))
	if err == nil || !strings.Contains(err.Error(), "write HTML report") {
		t.Fatalf("err = %v, want a wrapped write error", err)
	}
}

var (
	markdownHeading = regexp.MustCompile(`(?m)^## (.+)$`)
	htmlHeading     = regexp.MustCompile(`<h2>([^<]+)</h2>`)
)

// TestHTMLHeadingsMatchMarkdown: with every section on, HTML has
// Markdown's sections in the same order, so a section added to one
// builder and not the other fails here (ADR 0009 HTML amendment).
func TestHTMLHeadingsMatchMarkdown(t *testing.T) {
	in := sampleInput(t, true)
	in.Discovery = Discovery{WholeFiles: 2, Batches: []BatchNote{{Batch: 1, Files: 2, Cause: CauseCanaryMissed}}}
	in.Verification = Verification{Status: VerificationAppBuilt}
	in.Baseline = BaselineUse{On: true, Entries: 1, Unmatched: 1}
	out := render(t, newTestReport(t, in))
	var md, page []string
	for _, m := range markdownHeading.FindAllStringSubmatch(string(out["md"]), -1) {
		md = append(md, m[1])
	}
	for _, m := range htmlHeading.FindAllStringSubmatch(string(out["html"]), -1) {
		page = append(page, m[1])
	}
	if len(md) < 9 || !slices.Equal(md, page) {
		t.Errorf("headings differ:\nMarkdown %q\nHTML     %q", md, page)
	}
}
