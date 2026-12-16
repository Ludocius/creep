package ciscripts

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestTestShardSummarizesTimeShare (#682): in CI the shard appends each
// package's share of the -timeout to the job summary, largest first, so a
// package nearing the 60 % limit shows before it fails the shard. The
// summary is written also when the shard fails, over the share or because
// a go test process failed (a timeout panic), says so when -timeout 0
// turns the limit off, is not written outside CI, makes no row of a package
// name that could break the table, and an unwritable summary fails the shard
// instead of hiding the trend.
func TestTestShardSummarizesTimeShare(t *testing.T) {
	full := module + "/cmd/creep " + module + "/internal/redact " + module + "/internal/reader " + module + "/internal/gateway " + module + "/internal/calibrate " + module + "/internal/sandbox " + cliPackage
	header := "share of the 600s -timeout per package (over 60 % fails, #607)"
	tests := []struct {
		name, shard, pkgs, slow, secs, fail string
		timeout                             []string
		summary                             string // "" unset, "dir" a directory
		wantCode                            int
		wantFirst                           string // the first table row
		want, wantNot                       []string
	}{
		{"split part leads", "1", full, redactPackage, "300.000", "", nil, "file", 0,
			"| `internal/redact` | part 1 of 4 | 300.000 s | 50.0 % |",
			[]string{header, "| `internal/reader` | shared | 1.000 s | 0.1 % |", "| `internal/redact` | part 4 of 4 | 300.000 s | 50.0 % |"}, nil},
		{"shared call leads", "2", full, module + "/cmd/creep", "359.999", "", nil, "file", 0,
			"| `cmd/creep` | shared | 359.999 s | 59.9 % |",
			[]string{"| `internal/cli` | part 4 of 4 | 1.000 s | 0.1 % |", "| `internal/sandbox` | part 2 of 2 | 1.000 s | 0.1 % |"},
			[]string{"internal/reader"}},
		{"over the share still summarized", "1", full, redactPackage, "400.000", "", nil, "file", 1,
			"| `internal/redact` | part 1 of 4 | 400.000 s | 66.6 % |", []string{header}, nil},
		{"other timeout", "1", full, redactPackage, "45.000", "", []string{"-timeout", "90s"}, "file", 0,
			"| `internal/redact` | part 1 of 4 | 45.000 s | 50.0 % |", []string{"share of the 90s -timeout"}, nil},
		{"timeout off", "1", full, redactPackage, "99999.000", "", []string{"-timeout", "0"}, "file", 0,
			"", []string{"-timeout 0: no limit, so no share."}, []string{"| Package |"}},
		{"crafted package name", "2", full + " " + module + "/x|y " + module + "/a`b", "", "", "", nil, "file", 0,
			"", []string{"| `internal/cli` |"}, []string{"x|y", "a`b"}},
		{"failed go test process still summarized", "1", full, redactPackage, "300.000", module + "/internal/reader", nil, "file", 1,
			"| `internal/redact` | part 1 of 4 | 300.000 s | 50.0 % |", []string{header, "| `internal/redact` | part 4 of 4 |"}, []string{"| shared |"}},
		{"outside CI", "1", full, redactPackage, "300.000", "", nil, "", 0, "", nil, nil},
		{"unwritable summary", "1", full, redactPackage, "300.000", "", nil, "dir", 1, "", nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "summary.md")
			env := map[string]string{"FAKE_PKGS": tt.pkgs, "FAKE_SLOW": tt.slow, "FAKE_TIME": tt.secs, "FAKE_FAIL": tt.fail}
			switch tt.summary {
			case "file":
				env["GITHUB_STEP_SUMMARY"] = path
			case "dir":
				env["GITHUB_STEP_SUMMARY"] = dir
			}
			r, _ := runShardWith(t, env, append([]string{tt.shard, "-count=1"}, tt.timeout...)...)
			if r.code != tt.wantCode {
				t.Fatalf("exit %d, want %d: %s", r.code, tt.wantCode, r.out)
			}
			if tt.summary == "dir" && !strings.Contains(r.out, "cannot write the job summary") {
				t.Fatalf("an unwritable summary failed without naming it: %s", r.out)
			}
			got := readIfExists(t, path)
			if tt.summary != "file" && got != "" {
				t.Fatalf("summary written outside CI: %s", got)
			}
			checkSummary(t, got, tt.wantFirst, tt.want, tt.wantNot)
		})
	}
}

// checkSummary checks summary's first table row and the text it must and
// must not hold.
func checkSummary(t *testing.T, summary, first string, want, wantNot []string) {
	t.Helper()
	if first != "" {
		_, rows, _ := strings.Cut(summary, "| --- | --- | --- | --- |\n")
		if row, _, _ := strings.Cut(rows, "\n"); row != first {
			t.Errorf("first row %q, want %q:\n%s", row, first, summary)
		}
	}
	for _, w := range want {
		if !strings.Contains(summary, w) {
			t.Errorf("summary lacks %q:\n%s", w, summary)
		}
	}
	for _, w := range wantNot {
		if strings.Contains(summary, w) {
			t.Errorf("summary holds %q:\n%s", w, summary)
		}
	}
}
