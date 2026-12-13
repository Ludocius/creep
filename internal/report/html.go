package report

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"slices"
)

// htmlPara is one paragraph; Strong marks a warning that must stand out.
type htmlPara struct {
	Text   string
	Strong bool
}

// htmlCell is one table cell; Code prints it as a code element, for
// values that come from the repository, egress.log or a closed enum.
type htmlCell struct {
	Text string
	Code bool
}

type htmlTable struct {
	Head []string
	Rows [][]htmlCell
}

// htmlSection is one report section. Every field holds plain text: the
// template escapes it, so no builder writes markup.
type htmlSection struct {
	Heading string
	Before  []htmlPara
	Table   *htmlTable
	Items   []string
	After   []htmlPara
}

type htmlView struct {
	Header   string
	Sections []htmlSection
}

// htmlPage is the whole report. It loads nothing: the CSS is inline, there
// is no script, link or image, and the CSP forbids every other source, so
// opening the file makes no network call (invariant 5). Every value passes
// through visibleHTML (control, format and bidi runes shown as escapes) and
// then html/template's contextual escaping.
var htmlPage = template.Must(template.New("report").Funcs(template.FuncMap{"v": visibleHTML}).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">
<meta name="referrer" content="no-referrer">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>creep report</title>
<style>
body{font:15px/1.5 system-ui,sans-serif;max-width:72rem;margin:0 auto;padding:1rem;color:#1b1b1b;background:#fff}
h1,h2{line-height:1.2}
table{border-collapse:collapse;margin:.5rem 0;display:block;overflow-x:auto}
th,td{border:1px solid #c8c8c8;padding:.25rem .5rem;text-align:left;vertical-align:top}
code{font:13px ui-monospace,monospace;overflow-wrap:anywhere;white-space:pre-wrap}
.alert{border-left:4px solid #b00020;padding-left:.5rem}
@media (prefers-color-scheme:dark){body{color:#e6e6e6;background:#151515}th,td{border-color:#444}.alert{border-color:#ff6b81}}
</style>
</head>
<body>
<h1>creep report</h1>
<p>{{v .Header}}</p>
{{range .Sections}}<section>
{{with .Heading}}<h2>{{v .}}</h2>
{{end}}{{range .Before}}{{template "para" .}}{{end}}{{with .Table}}<table>
<thead><tr>{{range .Head}}<th>{{v .}}</th>{{end}}</tr></thead>
<tbody>
{{range .Rows}}<tr>{{range .}}<td>{{if .Code}}<code>{{v .Text}}</code>{{else}}{{v .Text}}{{end}}</td>{{end}}</tr>
{{end}}</tbody>
</table>
{{end}}{{with .Items}}<ul>
{{range .}}<li>{{v .}}</li>
{{end}}</ul>
{{end}}{{range .After}}{{template "para" .}}{{end}}</section>
{{end}}</body>
</html>
{{define "para"}}{{if .Strong}}<p class="alert"><strong>{{v .Text}}</strong></p>{{else}}<p>{{v .Text}}</p>{{end}}
{{end}}`))

// WriteHTML writes r as one self-contained HTML page with the sections
// Markdown has: run status, findings, coverage, not-evaluated files and
// data handling. Nothing is written when rendering fails.
func WriteHTML(w io.Writer, r *Report) error {
	var b bytes.Buffer
	if err := htmlPage.Execute(&b, htmlReportView(r)); err != nil {
		return fmt.Errorf("render HTML report: %w", err)
	}
	if _, err := w.Write(b.Bytes()); err != nil {
		return fmt.Errorf("write HTML report: %w", err)
	}
	return nil
}

func htmlReportView(r *Report) htmlView {
	view := htmlView{
		Header: fmt.Sprintf("%s %s (commit %s) · report schema %d", r.Tool.Name, r.Tool.Version, r.Tool.Commit, r.SchemaVersion),
		Sections: []htmlSection{
			htmlRunSection(r),
			htmlFindingsSection(r.Findings),
			htmlNeedsReviewSection(r.Findings),
			htmlSuppressedSection(r.Baseline, r.Findings),
			htmlClassesSection(r.Coverage.Classes),
			htmlNotLookedForSection(),
			htmlNotEvaluatedSection(r.Coverage),
			htmlDiscoverySection(r.Discovery),
			htmlScannersSection(r.Coverage.Scanners),
			htmlVerificationSection(r.Verification),
			htmlDataHandlingSection(r.DataHandling, r.Discovery.WholeFiles),
		},
	}
	view.Sections = slices.DeleteFunc(view.Sections, htmlSection.empty)
	return view
}
