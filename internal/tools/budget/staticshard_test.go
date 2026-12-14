package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// staticChecks are the static checks make check runs besides its go test
// run. A new one is added here and to STATIC_1 or STATIC_2 in the Makefile.
var staticChecks = []string{"fmt-check", "lint", "tidy", "vet", "test386", "budget", "map-check", "notices-check"}

// TestStaticChecksRunOnce (#512): the two CI test shards of each OS split
// make check's static checks (STATIC_1 and STATIC_2, run by make check-shard
// SHARD=1 or 2), so each runs in exactly one shard, every one is a Makefile
// target, and make check runs both halves (TestNonRaceTestJobIsRequired pins
// the check and check-shard lines).
func TestStaticChecksRunOnce(t *testing.T) {
	makefile := strings.ReplaceAll(readRepoFile(t, "Makefile"), "\r\n", "\n")
	shard1 := strings.Fields(makeVar(t, makefile, "STATIC_1"))
	shard2 := strings.Fields(makeVar(t, makefile, "STATIC_2"))
	for _, why := range staticSplitProblems(shard1, shard2, staticChecks) {
		t.Error("Makefile: " + why)
	}
	for _, name := range staticChecks {
		if !regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + `:`).MatchString(makefile) {
			t.Errorf("Makefile: no %s target", name)
		}
	}
}

// staticSplitProblems lists each check of want that the two shards do not
// run exactly once, and each check they run that want does not name.
func staticSplitProblems(shard1, shard2, want []string) []string {
	var problems []string
	count := map[string]int{}
	for _, name := range append(slices.Clone(shard1), shard2...) {
		count[name]++
	}
	for _, name := range want {
		if count[name] != 1 {
			problems = append(problems, fmt.Sprintf("static check %s runs in %d shards, want 1", name, count[name]))
		}
	}
	for name := range count {
		if !slices.Contains(want, name) {
			problems = append(problems, fmt.Sprintf("static check %s is not one make check runs", name))
		}
	}
	slices.Sort(problems)
	return problems
}

// TestMakeCheckRunsEveryShard (#551 T3, T4): make check runs every static
// check and every test whatever SHARD the environment or the command line
// holds, and make check-shard refuses any SHARD but 1 or 2 before it runs
// anything.
func TestMakeCheckRunsEveryShard(t *testing.T) {
	makeBin, err := exec.LookPath("make")
	if err != nil {
		t.Skip("make not installed; CI's test and protections jobs have it")
	}
	everything := []string{"gofmt -l", "go mod tidy -diff", "go vet ./...", "GOARCH=386 go test", "go run ./internal/tools/budget", "go run ./internal/tools/pkgmap -check", "go run ./internal/tools/notices -check", `shard all"`}
	refused := []string{"check-shard needs SHARD=1 or SHARD=2"}
	tests := []struct {
		name     string
		env      string // SHARD in the environment; "" leaves it unset
		args     []string
		wantCode int
		want     []string
	}{
		{"check", "", []string{"-n", "check"}, 0, everything},
		{"check with SHARD=1 exported", "1", []string{"-n", "check"}, 0, everything},
		{"check with SHARD=2 exported", "2", []string{"-n", "check"}, 0, everything},
		{"check with SHARD=1 given", "", []string{"-n", "check", "SHARD=1"}, 0, everything},
		{"check-shard 1", "1", []string{"-n", "check-shard"}, 0, []string{"go vet ./...", `shard 1"`}},
		{"check-shard 2", "2", []string{"-n", "check-shard"}, 0, []string{"go run ./internal/tools/budget", `shard 2"`}},
		{"check-shard all refused", "", []string{"check-shard", "SHARD=all"}, 2, refused},
		{"check-shard unset refused", "", []string{"check-shard"}, 2, refused},
		{"check-shard 3 refused", "3", []string{"check-shard"}, 2, refused},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, code := runMake(t, makeBin, tt.env, tt.args)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d: %s", code, tt.wantCode, out)
			}
			for _, w := range tt.want {
				if !strings.Contains(out, w) {
					t.Errorf("output lacks %q: %s", w, out)
				}
			}
			if tt.wantCode != 0 && strings.Contains(out, "go ") {
				t.Errorf("a refused shard ran a command first: %s", out)
			}
		})
	}
}

// runMake runs make in the repository root with only the SHARD env sets
// (none when empty): an outer make's flags and SHARD are dropped.
func runMake(t *testing.T, makeBin, shard string, args []string) (string, int) {
	t.Helper()
	cmd := exec.Command(makeBin, append([]string{"--no-print-directory"}, args...)...) //nolint:gosec // G204: the repository's own Makefile, fixed targets
	cmd.Dir = repoRoot
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains([]string{"SHARD", "MAKEFLAGS", "MFLAGS", "MAKELEVEL"}, strings.ToUpper(name))
	})
	if shard != "" {
		cmd.Env = append(cmd.Env, "SHARD="+shard)
	}
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return string(out), exit.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(out), 0
}

// Each way a split can drop, repeat or invent a static check is reported.
func TestStaticSplitProblems(t *testing.T) {
	want := []string{"vet", "budget", "lint"}
	tests := []struct {
		name           string
		shard1, shard2 []string
		problems       string
	}{
		{"split", []string{"vet", "lint"}, []string{"budget"}, ""},
		{"all in one shard", []string{"vet", "lint", "budget"}, nil, ""},
		{"dropped", []string{"vet"}, []string{"budget"}, "static check lint runs in 0 shards, want 1"},
		{"in both shards", []string{"vet", "lint"}, []string{"budget", "vet"}, "static check vet runs in 2 shards, want 1"},
		{"twice in one shard", []string{"vet", "vet", "lint"}, []string{"budget"}, "static check vet runs in 2 shards, want 1"},
		{"unknown", []string{"vet", "lint"}, []string{"budget", "fmt"}, "static check fmt is not one make check runs"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := strings.Join(staticSplitProblems(tt.shard1, tt.shard2, want), "; "); got != tt.problems {
				t.Errorf("problems = %q, want %q", got, tt.problems)
			}
		})
	}
}
