package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/report"
)

// TestScanListsInstalledTreeOnce (#476, ADR 0043): creep scan lists each
// ignored, untracked tree once, unwalked, as vendor_tree, only under an
// index that agrees with the working tree and with nothing tracked at,
// under or above it. An ignored directory holding a tracked file, a tree
// under an index that disagrees, and a repository with no index keep the
// file-by-file rules (ADR 0039): code there is read or listed per file, the
// vendor bound and the fail-closed rewalk hold, and the JSON report's
// not_evaluated list and vendor totals say exactly that.
func TestScanListsInstalledTreeOnce(t *testing.T) {
	big := strings.Repeat("module.exports = 1\n", 400)
	tracked := []string{".gitignore", "main.py"}
	tests := []struct {
		name       string
		files      map[string]string
		wantCode   int
		wantReason string
		wantGaps   []string // not_evaluated as path:reason, in order
		wantVendor *report.VendorSkipped
		wantOut    string
	}{
		{"nested install", withGitIndex(map[string]string{"main.py": helloRoute, ".gitignore": "node_modules/\n",
			"node_modules/a/index.js": "a\n", "node_modules/a/node_modules/b/b.js": "b\n", "web/app.py": "x = 1\n", "web/node_modules/c/c.js": "c\n"},
			[]string{"node_modules", "web/node_modules"}),
			exitcode.OK, "", []string{"node_modules:vendor_tree", "web/node_modules:vendor_tree"}, nil,
			"vendor trees: 2 directories listed once without being walked"},
		{"ignored directory holding a tracked file", withGitIndex(map[string]string{"main.py": helloRoute, ".gitignore": "build/\n",
			"build/keep.py": "x = 1\n", "build/out.js": "@express"}, []string{"build/out.js"}),
			exitcode.GateExceeded, "", nil, nil, "probable  command_injection  build/out.js:"},
		{"disagreeing index, large install", plantedIndex(map[string]string{"main.py": helloRoute, ".gitignore": "node_modules/\n",
			"node_modules/lib/big.js": big, "node_modules/lib/more.js": big}, tracked, nil),
			exitcode.Incomplete, string(report.SkipVendorExceedsRead),
			[]string{"node_modules/lib/big.js:vendor_exceeds_read", "node_modules/lib/more.js:vendor_exceeds_read"},
			&report.VendorSkipped{Files: 2, Bytes: int64(2 * len(big))}, "node_modules/lib/big.js  vendor_exceeds_read"},
		{"disagreeing index, small install", plantedIndex(map[string]string{"main.py": helloRoute, ".gitignore": "deps/\n", "deps/x.py": "x = 1\n"}, tracked, nil),
			exitcode.OK, "", []string{"deps/x.py:vendor"}, &report.VendorSkipped{Files: 1, Bytes: 6}, "deps/x.py  vendor"},
		{"no index", map[string]string{"main.py": helloRoute, ".gitignore": "node_modules/\n", "node_modules/app/app.js": "@express"},
			exitcode.GateExceeded, "", nil, nil, "probable  command_injection  node_modules/app/app.js:"},
		{"only a tree beside the ignore file is rewalked and read", withGitIndex(map[string]string{".gitignore": "node_modules/\n",
			"node_modules/app/app.js": "@express"}, []string{"node_modules"}),
			exitcode.GateExceeded, "", nil, nil, "probable  command_injection  node_modules/app/app.js:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, tt.files, "")
			m := &fakeModel{verdict: map[string]string{"command_injection": "vulnerable"}}
			code, out, errOut := runScanWith(fakeDeps(m, calibrate.TierM), "scan", "--config", cfg)
			if code != tt.wantCode || !strings.Contains(out, tt.wantOut) {
				t.Fatalf("exit %d, want %d and %q\n%s\n%s", code, tt.wantCode, tt.wantOut, out, errOut)
			}
			if strings.Contains(errOut, "walking") {
				t.Errorf("walk progress off a terminal:\n%s", errOut)
			}
			checkJSONReport(t, tt.wantReason)
			rep, err := readLastReport()
			if err != nil {
				t.Fatal(err)
			}
			if gaps := reportGaps(rep, report.SkipTooLarge); !slices.Equal(gaps, tt.wantGaps) {
				t.Errorf("not_evaluated = %q, want %q", gaps, tt.wantGaps)
			}
			if v := rep.Coverage.VendorSkipped; (v == nil) != (tt.wantVendor == nil) || v != nil && *v != *tt.wantVendor {
				t.Errorf("vendor_skipped = %+v, want %+v", v, tt.wantVendor)
			}
		})
	}
}

// reportGaps is the report's not_evaluated list as path:reason, leaving
// out reason skip.
func reportGaps(rep *report.Report, skip report.SkipReason) []string {
	var out []string
	for _, g := range rep.Coverage.NotEvaluated {
		if g.Reason != skip {
			out = append(out, g.Path+":"+string(g.Reason))
		}
	}
	return out
}

// TestScanChangedListsInstalledTreeOnce (#476 field test): with --changed
// an ignored, untracked tree is one vendor_tree entry, not one unchanged
// entry per installed file, so the listing no longer grows with installs.
func TestScanChangedListsInstalledTreeOnce(t *testing.T) {
	files := map[string]string{"main.py": helloRoute, "lib.py": "x = 1\n", ".gitignore": "build/\n.gradle/\n"}
	for _, f := range []string{"build/classes/A.class", "build/tmp/a.txt", ".gradle/8.5/x.lock", ".gradle/8.5/y.bin"} {
		files[f] = "x\n"
	}
	cfg := scanRepo(t, withGitIndex(files, []string{"build", ".gradle"}), "")
	list := filepath.Join(t.TempDir(), "changed.txt")
	if err := os.WriteFile(list, []byte("main.py\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := runScanWith(fakeDeps(&fakeModel{}, calibrate.TierM), "scan", "--config", cfg, "--changed", list)
	if code != exitcode.OK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	rep, err := readLastReport()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{".gradle:vendor_tree", "build:vendor_tree", ".gitignore:unchanged", "lib.py:unchanged"}
	if gaps := reportGaps(rep, ""); !slices.Equal(gaps, want) {
		t.Errorf("not_evaluated = %q, want %q", gaps, want)
	}
}

// TestScanWalkOptions: creep scan lists proven trees once and prints walk
// progress only when stderr is a terminal (threat model R13), counts only
// and under its own name.
func TestScanWalkOptions(t *testing.T) {
	root := treeOnceRepo(t, map[string]string{"a.js": "a\n"})
	for name, stderr := range map[string]io.Writer{"buffer": &bytes.Buffer{}, "nil file": (*os.File)(nil)} {
		opts := scanWalkOptions(stderr, "creep scan", root)
		if !opts.treeOnce || opts.progress != nil {
			t.Errorf("%s: treeOnce %v, progress %v; want true and none", name, opts.treeOnce, opts.progress)
		}
	}
	// A character device stands in for a terminal where the platform's null
	// device is one (Linux, macOS): the scan then gets progress.
	if dev, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0); err == nil {
		defer dev.Close()
		if isTerminal(dev) && scanWalkOptions(dev, "creep scan", root).progress == nil {
			t.Error("no walk progress on a character device")
		}
	}
	var out bytes.Buffer
	p := startWalkProgress(&out, "creep scan", 2, func() func() time.Time {
		var clock time.Time
		return func() time.Time { clock = clock.Add(progressEvery); return clock }
	}())
	p.entry("secret-dir", true)
	p.entry("secret-dir/token.js", false)
	if got, want := out.String(), "creep scan: walking, 0 files seen, top-level directory 1 of 2\ncreep scan: walking, 1 files seen, top-level directory 1 of 2\n"; got != want {
		t.Errorf("progress = %q, want %q", got, want)
	}
}

// TestWalkNoticesNameTheCommand: the walk's notices and progress carry the
// name of the command that walks, so creep resume never prints as creep
// scan (#572).
func TestWalkNoticesNameTheCommand(t *testing.T) {
	for _, cmd := range []string{"creep scan", "creep resume"} {
		t.Run(cmd, func(t *testing.T) {
			var whole bytes.Buffer
			noteWholeFiles(&whole, cmd, "http://127.0.0.1:1", 3, 1)
			if !strings.HasPrefix(whole.String(), cmd+": discovery sends up to 3 whole source files") {
				t.Errorf("whole-file notice %q, want it under %s", whole.String(), cmd)
			}
			root, err := os.OpenRoot(t.TempDir()) // no .git
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			var norepo bytes.Buffer
			noteNotRepository(&norepo, cmd, root)
			if !strings.HasPrefix(norepo.String(), cmd+": no .git") {
				t.Errorf("no-repository notice %q, want it under %s", norepo.String(), cmd)
			}
			// Where the null device is a character device, it stands in for
			// a terminal, so the walk progress name can be read.
			dev, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
			if err != nil {
				return
			}
			defer dev.Close()
			if p := scanWalkOptions(dev, cmd, root).progress; p != nil && p.cmd != cmd {
				t.Errorf("walk progress under %q, want %q", p.cmd, cmd)
			}
		})
	}
}
