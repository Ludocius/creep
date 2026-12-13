package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
)

// Acceptance (#480): a scan whose reader leaves a sink undecided, by an
// inconclusive answer or one refused as invalid output, writes it to the
// Needs manual review section of report.md, with the reason; a scan that
// decides every sink writes no such section.
func TestScanListsUndecidedSinks(t *testing.T) {
	tests := []struct {
		name    string
		verdict map[string]string
		code    int
		want    []string // in report.md
	}{
		{"inconclusive", map[string]string{"sql_injection": "vulnerable", "ssrf": "inconclusive"}, exitcode.Incomplete,
			[]string{"## Needs manual review", "| `sink-3` | `ssrf` | `app.py:61` | `inconclusive` | 61 |"}},
		{"invalid output", map[string]string{"sql_injection": "invalid", "ssrf": "vulnerable"}, exitcode.Incomplete,
			[]string{"## Needs manual review", "`sqli` | `app.py:44` | `invalid output` | none |"}},
		{"every sink decided", map[string]string{"sql_injection": "vulnerable", "ssrf": "not_vulnerable"}, exitcode.GateExceeded, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
			m := &fakeModel{verdict: tt.verdict}
			if code, out, errOut := runScanWith(fakeDeps(m, calibrate.TierM), "scan", "--config", cfg); code != tt.code {
				t.Fatalf("scan exit %d, want %d\n%s\n%s", code, tt.code, out, errOut)
			}
			md := readStateFile(t, "report.md")
			if tt.want == nil {
				if strings.Contains(md, "Needs manual review") {
					t.Fatalf("a run with every sink decided lists some for review:\n%s", md)
				}
				return
			}
			for _, w := range tt.want {
				if !strings.Contains(md, w) {
					t.Errorf("report.md lacks %q:\n%s", w, md)
				}
			}
		})
	}
}

func readStateFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(stateDir, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
