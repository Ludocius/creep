package main

import (
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
)

// maxBudgetSourceLines is the cap docs/architecture.md §6 sets on this
// package's non-test source lines. It went over unseen twice (v0.3, v0.9),
// so a test holds it now (#677); raising it needs a reason in §6.
const maxBudgetSourceLines = 1982

// packageSourceLines counts the newlines of the non-test .go files directly
// in fsys, as §6 measures a package: no subpackages, no testdata.
func packageSourceLines(fsys fs.FS) (int64, error) {
	names, err := fs.Glob(fsys, "*.go")
	if err != nil {
		return 0, err
	}
	var n int64
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return 0, fmt.Errorf("read %s: %w", name, err)
		}
		n += int64(countLines(data))
	}
	return n, nil
}

// The live package stays under its §6 cap, and §6 names the same cap.
func TestBudgetSourceUnderCap(t *testing.T) {
	n, err := packageSourceLines(os.DirFS("."))
	if err != nil {
		t.Fatal(err)
	}
	assertOneProblem(t, checkCap("internal/tools/budget source", n, maxBudgetSourceLines, "lines"), "")
	doc, err := os.ReadFile("../../../docs/architecture.md")
	if err != nil {
		t.Fatal(err)
	}
	if !rowNamesCap(string(doc), maxBudgetSourceLines) {
		t.Errorf("docs/architecture.md §6 tools/budget row does not say \"cap is %d source lines\"", maxBudgetSourceLines)
	}
}

// rowNamesCap reports whether the §6 row of tools/budget, and not some other
// line, says the cap.
func rowNamesCap(doc string, limit int) bool {
	want := fmt.Sprintf("cap is %d source lines", limit)
	for _, line := range strings.Split(doc, "\n") {
		if strings.HasPrefix(line, "| `tools/budget` |") && strings.Contains(line, want) {
			return true
		}
	}
	return false
}

// Only the tools/budget row counts: the cap in another row, in prose or
// a different number fails.
func TestRowNamesCap(t *testing.T) {
	tests := []struct {
		name string
		doc  string
		want bool
	}{
		{"in the row", "| `tools/budget` | 1 / 2 | 5 | 0 | none | The cap is 10 source lines. |\n", true},
		{"other number", "| `tools/budget` | 1 / 2 | 5 | 0 | none | The cap is 11 source lines. |\n", false},
		{"other row", "| `tools/budget` | 1 / 2 | Keep. |\n| `cli` | The cap is 10 source lines. |\n", false},
		{"prose", "The cap is 10 source lines.\n| `tools/budget` | 1 / 2 | Keep. |\n", false},
		{"look-alike row", "| `tools/budget2` | The cap is 10 source lines. |\n", false},
		{"no row", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rowNamesCap(tt.doc, 10); got != tt.want {
				t.Errorf("rowNamesCap() = %v, want %v", got, tt.want)
			}
		})
	}
}

// The count holds every non-test .go file at the top of the package, and
// only those: one line over the cap fails, tests, subpackages and other
// files do not count, a missing final newline counts a line.
func TestPackageSourceLines(t *testing.T) {
	lines := func(n int) *fstest.MapFile { return &fstest.MapFile{Data: []byte(strings.Repeat("//\n", n))} }
	tests := []struct {
		name  string
		files fstest.MapFS
		want  string // the one problem at a cap of 10; "" means none
	}{
		{"empty", fstest.MapFS{}, ""},
		{"at the cap over two files", fstest.MapFS{"a.go": lines(4), "b.go": lines(6)}, ""},
		{"one over", fstest.MapFS{"a.go": lines(4), "b.go": lines(7)}, "is 11 lines, cap is 10"},
		{"last line without newline", fstest.MapFS{"a.go": {Data: []byte(strings.Repeat("//\n", 10) + "x")}}, "is 11 lines"},
		{"CRLF counts once", fstest.MapFS{"a.go": {Data: []byte(strings.Repeat("//\r\n", 11))}}, "is 11 lines"},
		{"build-tagged file counts", fstest.MapFS{"a_plan9.go": lines(11)}, "is 11 lines"},
		{"tests do not count", fstest.MapFS{"a.go": lines(10), "a_test.go": lines(500)}, ""},
		{"subpackages do not count", fstest.MapFS{"a.go": lines(10), "sub/b.go": lines(500)}, ""},
		{"testdata does not count", fstest.MapFS{"a.go": lines(10), "testdata/b.go": lines(500)}, ""},
		{"other files do not count", fstest.MapFS{"a.go": lines(10), "notes.md": lines(500)}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := packageSourceLines(tt.files)
			if err != nil {
				t.Fatal(err)
			}
			assertOneProblem(t, checkCap("source", n, 10, "lines"), tt.want)
		})
	}
}

// A .go entry that cannot be read is an error, never a smaller count.
func TestPackageSourceLinesUnreadable(t *testing.T) {
	if _, err := packageSourceLines(fstest.MapFS{"a.go/b": {Data: []byte("//\n")}}); err == nil {
		t.Error("packageSourceLines() counted a directory named a.go")
	}
}

// The file cap holds for the CI shell scripts (#680): one line over fails,
// in either directory; scripts elsewhere or nested deeper are not CI steps
// this cap covers; a match that is not a regular file fails unread.
func TestShellLineProblems(t *testing.T) {
	sh := func(n int) *fstest.MapFile { return &fstest.MapFile{Data: []byte(strings.Repeat("echo\n", n))} }
	tests := []struct {
		name  string
		files fstest.MapFS
		want  []string
	}{
		{"none", fstest.MapFS{}, nil},
		{"at the cap", fstest.MapFS{".github/scripts/a.sh": sh(400), "action/b.sh": sh(400)}, nil},
		{"one over in scripts", fstest.MapFS{".github/scripts/a.sh": sh(401)}, []string{".github/scripts/a.sh is 401 lines, cap is 400"}},
		{"one over in action", fstest.MapFS{"action/b.sh": sh(401)}, []string{"action/b.sh is 401 lines, cap is 400"}},
		{"both over", fstest.MapFS{".github/scripts/a.sh": sh(500), "action/b.sh": sh(401)}, []string{".github/scripts/a.sh is 500 lines", "action/b.sh is 401 lines"}},
		{"no final newline", fstest.MapFS{"action/b.sh": {Data: []byte(strings.Repeat("echo\n", 400) + "exit")}}, []string{"action/b.sh is 401 lines"}},
		{"outside the CI dirs", fstest.MapFS{"website/tapes/a.sh": sh(900), ".github/scripts/sub/a.sh": sh(900)}, nil},
		{"other extensions", fstest.MapFS{".github/scripts/a.bash": sh(900), "action/a.yml": sh(900)}, nil},
		{"named pipe", fstest.MapFS{".github/scripts/a.sh": {Mode: fs.ModeNamedPipe}}, []string{".github/scripts/a.sh is not a regular file"}},
		{"symlink", fstest.MapFS{"action/b.sh": {Mode: fs.ModeSymlink, Data: []byte("x.sh")}, "action/x.sh": sh(1)}, []string{"action/b.sh is not a regular file"}},
		{"directory", fstest.MapFS{"action/b.sh/c": sh(1)}, []string{"action/b.sh is not a regular file"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := shellLineProblems(tt.files)
			if err != nil {
				t.Fatal(err)
			}
			assertMentions(t, got, tt.want)
		})
	}
}

// lineProblems runs the shell check, so `make budget` fails on a long script.
func TestLineProblemsCoversShell(t *testing.T) {
	t.Parallel()
	root := writeTree(t, map[string]string{
		"go.mod":               "module example.com/m\n\ngo 1.24\n",
		"p/ok.go":              "package p\n",
		".github/scripts/a.sh": strings.Repeat("echo\n", 401),
	})
	got, err := lineProblems(config{root: root})
	if err != nil {
		t.Fatal(err)
	}
	assertMentions(t, got, []string{".github/scripts/a.sh is 401 lines, cap is 400"})
}
