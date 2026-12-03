package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/report"
)

// Acceptance (#411): report.formats: [html] writes .creep/report.html and
// nothing else, --format html prints the page, and the defaults stay json,
// markdown and sarif.
func TestScanHTMLReport(t *testing.T) {
	tests := []struct {
		name    string
		config  string
		args    []string
		written []string
		absent  []string
		stdout  bool
	}{
		{"html only", "report:\n  formats: [html]\n", nil, []string{"report.html"}, []string{"report.json", "report.md", "report.sarif"}, false},
		{"defaults", "", nil, []string{"report.json", "report.md", "report.sarif"}, []string{"report.html"}, false},
		{"format flag", "", []string{"--format", "html"}, []string{"report.json"}, []string{"report.html"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"src/copy.c": cSource}, tt.config)
			args := append([]string{"scan", "--config", cfg}, tt.args...)
			code, out, errOut := runScanWith(fakeDeps(&fakeModel{}, calibrate.TierM), args...)
			if code != exitcode.OK {
				t.Fatalf("exit %d, want %d\n%s\n%s", code, exitcode.OK, out, errOut)
			}
			checkReportFiles(t, tt.written, tt.absent)
			if got := strings.HasPrefix(out, "<!DOCTYPE html>"); got != tt.stdout {
				t.Errorf("stdout is the HTML page: %v, want %v\n%s", got, tt.stdout, out)
			}
		})
	}
}

func checkReportFiles(t *testing.T, written, absent []string) {
	t.Helper()
	for _, name := range written {
		data, err := os.ReadFile(filepath.Join(".creep", name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "report.html" && !strings.Contains(string(data), "memory_safety") {
			t.Errorf("report.html lacks the not-looked-for list:\n%s", data)
		}
	}
	for _, name := range absent {
		if _, err := os.Lstat(filepath.Join(".creep", name)); err == nil {
			t.Errorf("%s written, want absent", name)
		}
	}
}

// Every report file name is a clean relative path (report.ValidPath), so no
// format can write outside .creep.
func TestReportNamesAreValidPaths(t *testing.T) {
	for format, name := range reportNames {
		if !report.ValidPath(name) || strings.Contains(name, "/") {
			t.Errorf("%s: report name %q is not a single valid file name", format, name)
		}
	}
}
