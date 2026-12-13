package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// staticChecks are the static checks make check runs besides its go test
// run. A new one is added here and to STATIC_1 or STATIC_2 in the Makefile.
var staticChecks = []string{"fmt-check", "lint", "tidy", "vet", "test386", "budget", "map-check"}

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
