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
	shardScript      = "../../../.github/scripts/test-shard.sh"
	module           = "github.com/Ludocius/creep"
	cliPackage       = module + "/internal/cli"
	sandboxPackage   = module + "/internal/sandbox"
	redactPackage    = module + "/internal/redact"
	calibratePackage = module + "/internal/calibrate"
)

// fakeShardGo stands in for go list and go test. go list ./... prints
// FAKE_PKGS (fails when it is "fail"); each go test call writes its
// arguments, one per line, to a file of its own in CALLS (the shard runs
// them at once), fails, with a marker on its output, when an argument
// equals FAKE_FAIL, and reports each package it tests as go test does:
// FAKE_SLOW in FAKE_TIME seconds, every other one in 1.000.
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
  echo "ok fake"
  for a in "$@"; do
    case "$a" in
    ` + module + `/*)
      secs=1.000
      [ "$a" = "${FAKE_SLOW:-}" ] && secs="$FAKE_TIME"
      printf 'ok  	%s	%ss
' "$a" "$secs" ;;
    esac
  done ;;
*) echo "unexpected go call: $*" >&2; exit 2 ;;
esac
`

// goCall is one go test call of the shard script.
type goCall struct {
	flags     []string // flags other than -run and -skip
	run, skip string
	pkgs      []string
	runsTop   func(name string) bool
}

// runShard runs the script for shard with fake go and returns its result
// and go test calls.
func runShard(t *testing.T, shard, pkgs, fail string) (result, []goCall) {
	t.Helper()
	return runShardWith(t, map[string]string{"FAKE_PKGS": pkgs, "FAKE_FAIL": fail}, shard, "-count=1", "-race")
}

// runShardWith runs the script with fake go, env added to its environment
// and args, and returns its result and go test calls.
func runShardWith(t *testing.T, env map[string]string, args ...string) (result, []goCall) {
	t.Helper()
	calls := t.TempDir()
	bin := fakes(t, map[string]string{"go": fakeShardGo})
	env["CALLS"] = calls
	r := runBash(t, shardScript, t.TempDir(), bin, env, args...)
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
	c.runsTop = func(name string) bool {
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

// topTests are the top-level tests, fuzz targets and examples go test can
// run in the package in dir.
func topTests(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("%s test files: %v", dir, err)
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

// splitPackages are the packages the script splits by test name, with the
// directory of their tests.
var splitPackages = map[string]string{
	cliPackage: "../../cli", sandboxPackage: "../../sandbox",
	redactPackage: "../../redact", calibratePackage: "../../calibrate",
}

// unlistedTests are top-level names no split package has yet: a new test,
// one that extends a listed name, and a fuzz target and example. Each must
// run exactly once; outside internal/cli, whose parts are name ranges, the
// last part (the one without -run) must be the one that runs it (#646).
var unlistedTests = []string{
	"TestZzzAddedLater", "TestContextProbeRefusalsAddedLater", "TestRedactSplitPrivateKeyAddedLater",
	"TestRealBuildIsOfflineAddedLater", "FuzzAddedLater", "ExampleAddedLater",
}

// TestTestShardCoversEverything (#512, #607): shards 1 and 2 together run
// every package of go list ./... and every test of the split packages
// (internal/cli, internal/sandbox, internal/redact, internal/calibrate)
// exactly once, with the flags make check passed (so -race reaches every
// package on Linux), and "all" does the same alone. Each part of a split
// package runs as a go test process of its own; each shard runs one sandbox
// part, so the two never share an engine in CI.
func TestTestShardCoversEverything(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the shard script runs under bash; CI tests it on Linux")
	}
	pkgs := realPackages(t)
	tests := map[string][]string{}
	for pkg, dir := range splitPackages {
		tests[pkg] = topTests(t, dir)
		if !slices.Contains(pkgs, pkg) || len(tests[pkg]) < 50 {
			t.Fatalf("go list ./... has no %s or it has only %d tests", pkg, len(tests[pkg]))
		}
		// Names no part lists, as a test added later has (#646).
		tests[pkg] = append(tests[pkg], unlistedTests...)
	}
	for _, shards := range [][]string{{"1", "2"}, {"all"}} {
		ranPkg, ranTest, procs := map[string]int{}, map[string]int{}, map[string]int{}
		for _, shard := range shards {
			r, calls := runShard(t, shard, strings.Join(pkgs, " "), "")
			if r.code != 0 {
				t.Fatalf("shard %s: exit %d: %s", shard, r.code, r.out)
			}
			for _, c := range calls {
				countCall(t, shard, c, tests, ranPkg, ranTest, procs)
			}
			if shard != "all" && procs[shard+" "+sandboxPackage] != 1 {
				t.Errorf("shard %s ran %d internal/sandbox parts, want 1 so two never share an engine", shard, procs[shard+" "+sandboxPackage])
			}
		}
		for _, p := range pkgs {
			if _, split := splitPackages[p]; !split && ranPkg[p] != 1 {
				t.Errorf("shards %v: package %s ran %d times, want 1", shards, p, ranPkg[p])
			}
		}
		for pkg, names := range tests {
			for _, name := range names {
				if ranTest[pkg+" "+name] != 1 {
					t.Errorf("shards %v: %s %s ran %d times, want 1", shards, pkg, name, ranTest[pkg+" "+name])
				}
			}
			if procs[pkg] < 2 {
				t.Errorf("shards %v: %s ran in %d processes, want it split", shards, pkg, procs[pkg])
			}
		}
	}
}

// countCall adds one go test call of shard to the counts: every package it
// runs, every split-package test its -run and -skip select (at least one
// real test, so a made-up name never keeps an emptied part looking used),
// and its process.
func countCall(t *testing.T, shard string, c goCall, tests map[string][]string, ranPkg, ranTest, procs map[string]int) {
	t.Helper()
	if !slices.Equal(c.flags, []string{"-count=1", "-race"}) {
		t.Errorf("shard %s: go test flags %q, want make check's -count=1 -race", shard, c.flags)
	}
	for _, p := range c.pkgs {
		ranPkg[p]++
		if _, split := splitPackages[p]; !split {
			continue
		}
		procs[p]++
		procs[shard+" "+p]++
		if len(c.pkgs) != 1 {
			t.Errorf("shard %s: %s shares a go test call with %q", shard, p, c.pkgs)
		}
		matched := 0
		for _, name := range tests[p] {
			if !c.runsTop(name) {
				continue
			}
			ranTest[p+" "+name]++
			if !slices.Contains(unlistedTests, name) {
				matched++
			} else if c.run != "" && p != cliPackage {
				t.Errorf("shard %s: %s part -run %q takes %s, which no part lists; only the last part may", shard, p, c.run, name)
			}
		}
		// A renamed test would leave its part empty and its time in the
		// last part, unnoticed until that part passes the time share.
		if matched == 0 {
			t.Errorf("shard %s: %s part -run %q -skip %q runs no test", shard, p, c.run, c.skip)
		}
	}
	if c.run != "" || c.skip != "" {
		if _, split := splitPackages[strings.Join(c.pkgs, " ")]; !split {
			t.Errorf("shard %s: -run/-skip reach packages %q", shard, c.pkgs)
		}
	}
}

// TestTestShardFailsClosed: an unknown shard, a stale package list, a
// failed go list and a failed go test call (the shared one, a sandbox part's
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
		{"internal/sandbox gone", "2", strings.Replace(full, module+"/internal/sandbox ", "", 1), "", 2, "internal/sandbox is not a package", false},
		{"internal/cli gone", "all", strings.TrimSuffix(full, " "+cliPackage), "", 2, "internal/cli is not a package", false},
		{"internal/redact gone", "1", strings.Replace(full, module+"/internal/redact ", "", 1), "", 2, "internal/redact is not a package", false},
		{"internal/calibrate gone", "1", strings.Replace(full, module+"/internal/calibrate ", "", 1), "", 2, "internal/calibrate is not a package", false},
		{"go list fails", "all", "fail", "", 1, "broken module", false},
		{"package run fails", "2", full, module + "/cmd/creep", 1, "FAIL marker " + module + "/cmd/creep", true},
		{"sandbox part fails", "2", full, module + "/internal/sandbox", 1, "FAIL marker " + module + "/internal/sandbox", true},
		{"cli part fails", "2", full, "^Test[A-D]", 1, "FAIL marker ^Test[A-D]", true},
		{"redact part fails", "1", full, module + "/internal/redact", 1, "FAIL marker " + module + "/internal/redact", true},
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
