package ciscripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

const (
	shardScript = "../../../.github/scripts/test-shard.sh"
	module      = "github.com/Ludocius/creep"
	cliPackage  = module + "/internal/cli"
)

// fakeShardGo stands in for go list and go test. go list ./... prints
// FAKE_PKGS (fails when it is "fail"); each go test call writes its
// arguments, one per line, to a file of its own in CALLS (the shard runs
// them at once) and fails, with a marker on its output, when an argument
// equals FAKE_FAIL.
const fakeShardGo = `#!/usr/bin/env bash
case "$1 $2" in
"list -m") echo "` + module + `" ;;
"list ./...")
  if [ "$FAKE_PKGS" = fail ]; then echo "go: broken module" >&2; exit 1; fi
  printf '%s\n' $FAKE_PKGS ;;
test*)
  shift
  printf '%s\n' "$@" >"$(mktemp "$CALLS/call.XXXXXX")"
  for a in "$@"; do
    if [ -n "${FAKE_FAIL:-}" ] && [ "$a" = "$FAKE_FAIL" ]; then echo "FAIL marker $a"; exit 1; fi
  done
  echo "ok fake" ;;
*) echo "unexpected go call: $*" >&2; exit 2 ;;
esac
`

// goCall is one go test call of the shard script.
type goCall struct {
	flags      []string // flags other than -run and -skip
	run, skip  string
	pkgs       []string
	runsCLITop func(name string) bool
}

// runShard runs the script for shard with fake go and returns its result
// and go test calls.
func runShard(t *testing.T, shard, pkgs, fail string) (result, []goCall) {
	t.Helper()
	calls := t.TempDir()
	bin := fakes(t, map[string]string{"go": fakeShardGo})
	env := map[string]string{"FAKE_PKGS": pkgs, "FAKE_FAIL": fail, "CALLS": calls}
	r := runBash(t, shardScript, t.TempDir(), bin, env, shard, "-count=1", "-race")
	files, err := filepath.Glob(filepath.Join(calls, "call.*"))
	if err != nil {
		t.Fatal(err)
	}
	var out []goCall
	for _, f := range files {
		out = append(out, parseCall(t, readIfExists(t, f)))
	}
	return r, out
}

func parseCall(t *testing.T, logged string) goCall {
	t.Helper()
	var c goCall
	args := strings.Split(strings.TrimSuffix(logged, "\n"), "\n")
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case (a == "-run" || a == "-skip") && i+1 < len(args):
			if a == "-run" {
				c.run = args[i+1]
			} else {
				c.skip = args[i+1]
			}
			i++
		case strings.HasPrefix(a, "-"):
			c.flags = append(c.flags, a)
		default:
			c.pkgs = append(c.pkgs, a)
		}
	}
	// go test matches -run and -skip against top-level names unanchored.
	run, skip := regexp.MustCompile(c.run), regexp.MustCompile(c.skip)
	c.runsCLITop = func(name string) bool {
		return run.MatchString(name) && (c.skip == "" || !skip.MatchString(name))
	}
	return c
}

// realPackages is go list ./... of this module, read before any fake go
// is on PATH.
func realPackages(t *testing.T) []string {
	t.Helper()
	cmd := exec.Command("go", "list", "./...")
	cmd.Dir = "../../.."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list ./...: %v", err)
	}
	return strings.Fields(string(out))
}

// cliTests are the top-level tests, fuzz targets and examples go test can
// run in internal/cli.
func cliTests(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("../../cli/*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("internal/cli test files: %v", err)
	}
	decl := regexp.MustCompile(`(?m)^func ((?:Test|Fuzz|Example)\w*)\(`)
	var names []string
	for _, f := range files {
		data, err := os.ReadFile(f) //nolint:gosec // G304: this repository's own test files
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range decl.FindAllStringSubmatch(string(data), -1) {
			if m[1] != "TestMain" {
				names = append(names, m[1])
			}
		}
	}
	return names
}

// TestTestShardCoversEverything (#512): shards 1 and 2 together run every
// package of go list ./... and every internal/cli test exactly once, with
// the flags make check passed (so -race reaches every package on Linux),
// and "all" does the same alone. Each cli part, and internal/sandbox, runs
// as a process of its own, so they all start at once.
func TestTestShardCoversEverything(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the shard script runs under bash; CI tests it on Linux")
	}
	pkgs, tests := realPackages(t), cliTests(t)
	if !slices.Contains(pkgs, cliPackage) || len(tests) < 100 {
		t.Fatalf("go list ./... has no %s or it has only %d tests", cliPackage, len(tests))
	}
	for _, shards := range [][]string{{"1", "2"}, {"all"}} {
		var calls []goCall
		for _, shard := range shards {
			r, c := runShard(t, shard, strings.Join(pkgs, " "), "")
			if r.code != 0 {
				t.Fatalf("shard %s: exit %d: %s", shard, r.code, r.out)
			}
			calls = append(calls, c...)
		}
		ranPkg, ranTest := map[string]int{}, map[string]int{}
		cliProcs := 0
		for _, c := range calls {
			if !slices.Equal(c.flags, []string{"-count=1", "-race"}) {
				t.Errorf("shards %v: go test flags %q, want make check's -count=1 -race", shards, c.flags)
			}
			for _, p := range c.pkgs {
				ranPkg[p]++
				if p == module+"/internal/sandbox" && len(c.pkgs) != 1 {
					t.Errorf("shards %v: internal/sandbox shares a go test call with %q, want a process of its own", shards, c.pkgs)
				}
				if p != cliPackage {
					continue
				}
				cliProcs++
				if len(c.pkgs) != 1 {
					t.Errorf("shards %v: internal/cli shares a go test call with %q", shards, c.pkgs)
				}
				for _, name := range tests {
					if c.runsCLITop(name) {
						ranTest[name]++
					}
				}
			}
			if c.run != "" || c.skip != "" {
				if !slices.Equal(c.pkgs, []string{cliPackage}) {
					t.Errorf("shards %v: -run/-skip reach packages %q", shards, c.pkgs)
				}
			}
		}
		for _, p := range pkgs {
			if p != cliPackage && ranPkg[p] != 1 {
				t.Errorf("shards %v: package %s ran %d times, want 1", shards, p, ranPkg[p])
			}
		}
		for _, name := range tests {
			if ranTest[name] != 1 {
				t.Errorf("shards %v: internal/cli %s ran %d times, want 1", shards, name, ranTest[name])
			}
		}
		if cliProcs < 2 {
			t.Errorf("shards %v: internal/cli ran in %d processes, want it split", shards, cliProcs)
		}
	}
}

// TestTestShardFailsClosed: an unknown shard, a stale package list, a
// failed go list and a failed go test call (the shared one, a solo package's
// or an internal/cli part's) each fail the shard; the failed call's output
// is printed.
func TestTestShardFailsClosed(t *testing.T) {
	full := module + "/cmd/creep " + module + "/internal/redact " + module + "/internal/reader " + module + "/internal/gateway " + module + "/internal/calibrate " + module + "/internal/sandbox " + cliPackage
	tests := []struct {
		name, shard, pkgs, fail string
		wantCode                int
		wantOut                 string
		wantCalls               bool
	}{
		{"passes", "2", full, "", 0, "ok fake", true},
		{"unknown shard", "3", full, "", 2, `unknown shard "3"`, false},
		{"empty shard", "", full, "", 2, "usage", false},
		{"shard 1 package gone", "1", strings.Replace(full, module+"/internal/reader ", "", 1), "", 2, "internal/reader is not a package", false},
		{"solo package gone", "2", strings.Replace(full, module+"/internal/sandbox ", "", 1), "", 2, "internal/sandbox is not a package", false},
		{"internal/cli gone", "all", strings.TrimSuffix(full, " "+cliPackage), "", 2, "internal/cli is not a package", false},
		{"go list fails", "all", "fail", "", 1, "broken module", false},
		{"package run fails", "2", full, module + "/cmd/creep", 1, "FAIL marker " + module + "/cmd/creep", true},
		{"solo package fails", "2", full, module + "/internal/sandbox", 1, "FAIL marker " + module + "/internal/sandbox", true},
		{"cli part fails", "1", full, "^Test[A-D]", 1, "FAIL marker ^Test[A-D]", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, calls := runShard(t, tt.shard, tt.pkgs, tt.fail)
			if r.code != tt.wantCode || !strings.Contains(r.out, tt.wantOut) {
				t.Fatalf("exit %d, want %d with %q: %s", r.code, tt.wantCode, tt.wantOut, r.out)
			}
			if (len(calls) > 0) != tt.wantCalls {
				t.Errorf("%d go test calls, want any: %v", len(calls), tt.wantCalls)
			}
		})
	}
}
