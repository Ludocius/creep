package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// matrixDoc wraps rows in a §6 section between two others, so a row outside
// the section can be tested too.
func matrixDoc(rows ...string) string {
	return "## 5. Before\n\n| `before` | **Simplify.** |\n\n" + matrixHead + "\n\n| Component | Decision |\n|---|---|\n" +
		strings.Join(rows, "\n") + "\n\n## 7. After\n\n| `after` | **Trim.** |\n"
}

// A product package over the threshold needs a row, a tools package does
// not; a Simplify or Trim row needs a cap its package stays under; Keep and
// other rows need no cap; a row outside §6 does not count.
func TestMatrixProblems(t *testing.T) {
	sizes := map[string]int64{
		"redact": 600, "cli": largePackage + 1, "small": largePackage, "tools/budget": 5000,
		"gateway/gatewaytest": largePackage + 1,
	}
	cliRow := "| `cli` | 1 / 2 | **Watch.** Stays split. |"
	subRow := "| `gateway/gatewaytest` | **Keep.** |"
	tests := []struct {
		name string
		doc  string
		want []string
	}{
		{"every rule met", matrixDoc(cliRow, subRow, "| `redact` | **Simplify.** The cap is 600 source lines. |"), nil},
		{"large package without a row", matrixDoc(subRow), []string{"§6 has no row for `cli` (1501 source lines, over 1500)"}},
		{"large subpackage without a row", matrixDoc(cliRow), []string{"no row for `gateway/gatewaytest`"}},
		{"row only outside §6", "| `cli` | **Keep.** |\n" + matrixDoc(subRow), []string{"no row for `cli`"}},
		{"suffixed name counts", matrixDoc("| `cli` templates | **Keep.** |", subRow), nil},
		{"one over the cap", matrixDoc(cliRow, subRow, "| `redact` | **Simplify.** The cap is 599 source lines. |"), []string{"internal/redact is 600 source lines, over its §6 cap of 599"}},
		{"Trim one over the cap", matrixDoc(cliRow, subRow, "| `redact` | **Trim.** cap is 599 source lines |"), []string{"over its §6 cap of 599"}},
		{"Simplify without a cap", matrixDoc(cliRow, subRow, "| `redact` | **Simplify.** Features frozen. |"), []string{`row "redact" decides Simplify but states no`}},
		{"cap outside the decision cell", matrixDoc(cliRow, subRow, "| `redact` | cap is 900 source lines | **Trim.** |"), []string{`row "redact" decides Trim but states no`}},
		{"cap in another row", matrixDoc("| `cli` | **Keep.** The cap is 900 source lines. |", subRow, "| `redact` | **Simplify.** |"), []string{`row "redact" decides Simplify`}},
		{"capped package does not exist", matrixDoc(cliRow, subRow, "| `gone` | **Trim.** The cap is 10 source lines. |"), []string{`row "gone" caps a package that has no source`}},
		{"cap too large to read", matrixDoc(cliRow, subRow, "| `redact` | **Trim.** cap is 99999999999999999999 source lines |"), []string{"unreadable cap"}},
		{"Keep needs no cap", matrixDoc(cliRow, subRow, "| `redact` | **Keep.** |"), nil},
		{"Simplify mid-cell is not the decision", matrixDoc(cliRow, subRow, "| `redact` | **Keep.** Do not **Simplify** yet. |"), nil},
		{"rows without a package", matrixDoc(cliRow, subRow, "| presets (#7) | **Trim.** |", "| Agent loop | **Simplify.** |", "| `` | **Trim.** |"), nil},
		{"control bytes are quoted", matrixDoc(cliRow, subRow, "| `x\x1b[2J` | **Trim.** |"), []string{`row "x\x1b[2J"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, problem := matrixRows(tt.doc)
			if problem != "" {
				t.Fatal(problem)
			}
			assertProblems(t, matrixProblems(rows, sizes), tt.want...)
		})
	}
}

// A renamed or missing §6 heading fails rather than passes.
func TestMatrixRowsNeedsSection(t *testing.T) {
	for _, doc := range []string{"", "## 6. Maintainability\n| `cli` | **Keep.** |\n"} {
		if _, problem := matrixRows(doc); !strings.Contains(problem, "has no "+matrixHead) {
			t.Errorf("matrixRows(%q) problem = %q", doc, problem)
		}
	}
}

// Lines are counted per package as §6 measures them: own non-test .go files
// only, a missing final newline counts a line; tests, testdata, hidden
// directories and other files do not count; a subpackage is its own entry.
func TestPackageSourceLines(t *testing.T) {
	lines := func(n int) *fstest.MapFile { return &fstest.MapFile{Data: []byte(strings.Repeat("//\n", n))} }
	fsys := fstest.MapFS{
		"internal/a/a.go":               lines(4),
		"internal/a/b_windows.go":       {Data: []byte("//\n//")},
		"internal/a/a_test.go":          lines(900),
		"internal/a/testdata/x.go":      lines(900),
		"internal/a/notes.md":           lines(900),
		"internal/a/sub/c.go":           lines(3),
		"internal/a/.wt/d.go":           lines(900),
		"internal/tools/budget/main.go": {Data: []byte("//\r\n//\r\n")},
		"internal/only/x_test.go":       lines(9),
	}
	got, err := packageSourceLines(fsys)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{"a": 6, "a/sub": 3, "tools/budget": 2}
	if len(got) != len(want) {
		t.Fatalf("packageSourceLines() = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("packageSourceLines()[%q] = %d, want %d", k, got[k], v)
		}
	}
}

// A .go entry that is not a plain file, or a missing internal/, is an
// error, never a smaller count that could pass a cap.
func TestPackageSourceLinesFailsClosed(t *testing.T) {
	ok := &fstest.MapFile{Data: []byte("//\n")}
	tests := []struct {
		name string
		fsys fstest.MapFS
	}{
		{"no internal", fstest.MapFS{"docs/a.md": ok}},
		{"named pipe", fstest.MapFS{"internal/a/a.go": ok, "internal/a/p.go": {Mode: fs.ModeNamedPipe}}},
		{"symlink", fstest.MapFS{"internal/a/a.go": ok, "internal/a/l.go": {Mode: fs.ModeSymlink, Data: []byte("a.go")}}},
		{"oversized", fstest.MapFS{"internal/a/a.go": {Data: make([]byte, maxDocBytes+1)}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := packageSourceLines(tt.fsys); err == nil {
				t.Error("packageSourceLines() returned a count")
			}
		})
	}
}

// On a real tree too, a .go symlink to a file outside the repository fails.
func TestPackageSourceLinesRefusesSymlink(t *testing.T) {
	root := writeTree(t, map[string]string{"internal/a/a.go": "//\n", "outside/big.go": strings.Repeat("//\n", 9)})
	if os.Symlink(filepath.Join(root, "outside", "big.go"), filepath.Join(root, "internal", "a", "link.go")) != nil {
		t.Skip("symlinks need privileges on this host")
	}
	if _, err := packageSourceLines(os.DirFS(root)); err == nil {
		t.Error("packageSourceLines() counted a symlinked .go file")
	}
}

// The live matrix meets both rules (TestRepoPasses runs every check), and
// redact's §6 row keeps a cap, so the ratchet cannot be dropped silently.
func TestRedactRowIsCapped(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(matrixFile)))
	if err != nil {
		t.Fatal(err)
	}
	rows, problem := matrixRows(string(data))
	if problem != "" {
		t.Fatal(problem)
	}
	for _, r := range rows {
		if r.name == "redact" {
			if !cappedVerdict.MatchString(r.decision) || !capStated.MatchString(r.decision) {
				t.Errorf("§6 redact row %q has no Simplify or Trim cap", r.decision)
			}
			return
		}
	}
	t.Error("§6 has no redact row")
}
