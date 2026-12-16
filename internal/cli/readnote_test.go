package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/report"
)

// Acceptance (#576): the reader-depth line goes where the incomplete mark
// goes. In text it is in the summary on stdout, plus once in --stats, and
// never on stderr; in any other format (json, sarif, markdown, html) it is
// on stderr only (twice
// with --stats, whose block goes there too), so the report on stdout never
// carries it. It is printed escaped, and a run without the switch prints
// none.
func TestReadNotePlacement(t *testing.T) {
	const note = "reader: tier L reads at tier M's prompt and slice: the budget left plans 9 sinks that way, 3 at tier L's own (#545)"
	tests := []struct {
		format  string
		stats   bool
		note    string
		stdout  int // times the note is on stdout
		stderr  int // times the note is on stderr
		pattern string
	}{
		{"text", false, note, 1, 0, note},
		{"text", true, note, 2, 0, note},
		{"json", false, note, 0, 1, note},
		{"json", true, note, 0, 2, note},
		{"sarif", false, note, 0, 1, note},
		{"sarif", true, note, 0, 2, note},
		{"markdown", false, note, 0, 1, note},
		{"markdown", true, note, 0, 2, note},
		{"html", false, note, 0, 1, note},
		{"html", true, note, 0, 2, note},
		{"text", true, "", 0, 0, "reader: tier L"},
		{"json", true, "", 0, 0, "reader: tier L"},
		{"text", true, "reader: \x1b[2Jtier L", 2, 0, `reader: \x1b[2Jtier L`},
		{"json", true, "reader: \x1b[2Jtier L", 0, 2, `reader: \x1b[2Jtier L`},
	}
	for _, tt := range tests {
		name := tt.format
		if tt.stats {
			name += " with --stats"
		}
		t.Run(name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			e := env{stdout: &out, stderr: &errOut}
			s := &session{opts: globalOptions{stats: tt.stats}, stats: newRunStats(nil)}
			s.cfg.Output.Format = tt.format
			s.stats.setReadNote(tt.note)
			// As finish does: the result, then the stats block.
			if err := printScan(e, tt.format, s.limits, calibrate.Calibration{}, &report.Report{}, nil, tt.note); err != nil {
				t.Fatal(err)
			}
			s.printStats(e)
			if got := strings.Count(out.String(), tt.pattern); got != tt.stdout {
				t.Errorf("stdout has the line %d times, want %d:\n%s", got, tt.stdout, out.String())
			}
			if got := strings.Count(errOut.String(), tt.pattern); got != tt.stderr {
				t.Errorf("stderr has the line %d times, want %d:\n%s", got, tt.stderr, errOut.String())
			}
			if strings.ContainsRune(out.String()+errOut.String(), '\x1b') {
				t.Error("a control character reached the terminal unescaped")
			}
		})
	}
}
