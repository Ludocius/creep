package report

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// Acceptance (#716): the Data handling section and the text summary count
// as sent only the files of batches that reached the transport in this
// run; files of batches served from .creep/cache are named apart, and a
// fully cached run never says discovery sent files.
func TestCachedDiscoveryIsNotSent(t *testing.T) {
	tests := []struct {
		name   string
		d      Discovery
		want   string // in Markdown and HTML
		text   string // the text summary line
		forbid []string
	}{
		{"all sent", Discovery{WholeFiles: 3},
			"Discovery sent 3 whole source files, each redacted, to the model; reader requests sent slices.",
			"discovery: 3 whole source files sent, redacted", []string{"cache"}},
		{"all cached", Discovery{CachedFiles: 39},
			"Discovery sent no source files in this run: the replies for its 39 whole source files were served from .creep/cache.",
			"discovery: no whole source files sent; 39 served from .creep/cache, not sent again", []string{"Discovery sent 39", "39 whole source files sent"}},
		{"mixed", Discovery{WholeFiles: 2, CachedFiles: 5},
			"Discovery sent 2 whole source files, each redacted, to the model; 5 more were served from .creep/cache and not sent again",
			"discovery: 2 whole source files sent, redacted; 5 served from .creep/cache, not sent again", []string{"sent 7"}},
		{"none", Discovery{}, "", "discovery: 0 whole source files sent, redacted", []string{"Discovery sent", "cache"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := sampleInput(t, true)
			in.Discovery = tt.d
			out := render(t, newTestReport(t, in))
			for _, ext := range []string{"md", "html"} {
				page := string(out[ext])
				if tt.want != "" && !strings.Contains(page, tt.want) {
					t.Errorf("%s lacks %q:\n%s", ext, tt.want, page)
				}
				for _, f := range tt.forbid {
					if strings.Contains(page, f) {
						t.Errorf("%s says %q:\n%s", ext, f, page)
					}
				}
			}
			if got := tt.d.WholeFilesText(); got != tt.text {
				t.Errorf("text summary %q, want %q", got, tt.text)
			}
			if bytes.Contains(out["json"], []byte("cache")) || bytes.Contains(out["sarif"], []byte(".creep/cache")) {
				t.Error("JSON or SARIF carries the discovery cache count")
			}
		})
	}
}

// A negative count is refused, as any count report.New checks.
func TestNegativeDiscoveryCountsRefused(t *testing.T) {
	for _, d := range []Discovery{{WholeFiles: -1}, {CachedFiles: -1}} {
		if _, err := New(Input{Discovery: d}); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: err %v, want ErrInvalid", d, err)
		}
	}
}

// ADR 0017 D3: the inventory, the whole-file count and each failed batch's
// cause are in Markdown, never in JSON v1, so the JSON stays the contract
// and a missed canary is never read as a syntax error.
func TestDiscoveryInMarkdownOnly(t *testing.T) {
	in := sampleInput(t, true)
	in.Discovery = Discovery{
		WholeFiles: 7,
		Inventory:  []InventoryCount{{Kind: InventoryLanguage, ID: "go", Files: 5}, {Kind: InventoryManifest, ID: "gomod", Files: 1}},
		Batches:    []BatchNote{{Batch: 2, Files: 3, Cause: CauseCanaryMissed}, {Batch: 4, Files: 1, Cause: CauseInvalidReply}},
	}
	out := render(t, newTestReport(t, in))
	batches := []string{
		"Discovery sent 7 whole source files, each redacted",
		"discovery canary not found in batch 2: the model did not follow the instructions for this batch (3 files)",
		"discovery reply invalid for batch 4",
	}
	for ext, want := range map[string][]string{
		"md":   append(batches, "language `go` 5, manifest `gomod` 1"),
		"html": append(batches, "<h2>Inventory</h2>", "Files found: language go 5, manifest gomod 1."),
	} {
		for _, w := range want {
			if !strings.Contains(string(out[ext]), w) {
				t.Errorf("%s lacks %q:\n%s", ext, w, out[ext])
			}
		}
	}
	for _, leak := range []string{"gomod", "canary", "whole"} {
		if bytes.Contains(out["json"], []byte(leak)) || bytes.Contains(out["sarif"], []byte(leak)) {
			t.Errorf("JSON or SARIF carries %q", leak)
		}
	}
	plain := render(t, newTestReport(t, sampleInput(t, true)))
	for _, ext := range []string{"md", "html"} {
		if strings.Contains(string(plain[ext]), "Inventory") || strings.Contains(string(plain[ext]), "whole source files") {
			t.Errorf("%s names discovery for a report without it:\n%s", ext, plain[ext])
		}
	}
}
