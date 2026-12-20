package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

// matrixDoc wraps rows in a three-column §6 table between two other
// sections, so a row outside the section can be tested too.
func matrixDoc(rows ...string) string {
	return "## 5. Before\n\n| `before` | 1 | **Simplify.** |\n\n" + matrixHead + "\n\nMeasured by hand.\n\n| Component | Size | Decision |\n|---|---|---|\n" +
		strings.Join(rows, "\n") + "\n\n## 7. After\n\n| `after` | 1 | **Trim.** |\n"
}

// A product package over the threshold needs a row, a tools package does
// not; a Simplify or Trim row needs exactly one cap, in its decision cell;
// Keep and other rows need none, but a package stays under any cap its row
// states; a row outside §6 does not count; a row whose cell count is not
// the header's (an escaped \| included) fails instead of being read.
func TestMatrixProblems(t *testing.T) {
	sizes := map[string]int64{
		"redact": 600, "cli": largePackage + 1, "small": largePackage, "tools/budget": 5000,
		"gateway/gatewaytest": largePackage + 1,
	}
	cliRow := "| `cli` | 1 / 2 | **Watch.** Stays split. |"
	subRow := "| `gateway/gatewaytest` | 1 | **Keep.** |"
	tests := []struct {
		name string
		doc  string
		want []string
	}{
		{"every rule met", matrixDoc(cliRow, subRow, "| `redact` | 600 | **Simplify.** The cap is 600 source lines. |"), nil},
		{"large package without a row", matrixDoc(subRow), []string{"§6 has no row for `cli` (1001 source lines, over 1000)"}},
		{"large subpackage without a row", matrixDoc(cliRow), []string{"no row for `gateway/gatewaytest`"}},
		{"row only outside §6", "| `cli` | 1 | **Keep.** |\n" + matrixDoc(subRow), []string{"no row for `cli`"}},
		{"suffixed name counts", matrixDoc("| `cli` templates | 1 | **Keep.** |", subRow), nil},
		{"one over the cap", matrixDoc(cliRow, subRow, "| `redact` | 600 | **Simplify.** The cap is 599 source lines. |"), []string{"internal/redact is 600 source lines, over its §6 cap of 599"}},
		{"Trim one over the cap", matrixDoc(cliRow, subRow, "| `redact` | 600 | **Trim.** cap is 599 source lines |"), []string{"over its §6 cap of 599"}},
		{"Simplify without a cap", matrixDoc(cliRow, subRow, "| `redact` | 600 | **Simplify.** Features frozen. |"), []string{`row "redact" decides Simplify but states no`}},
		{"cap outside the decision cell", matrixDoc(cliRow, subRow, "| `redact` | cap is 900 source lines | **Trim.** |"), []string{`row "redact" decides Trim but states no`}},
		{"cap in another row", matrixDoc("| `cli` | 1 | **Keep.** The cap is 1001 source lines. |", subRow, "| `redact` | 600 | **Simplify.** |"), []string{`row "redact" decides Simplify`}},
		{"Watch one over the cap", matrixDoc("| `cli` | 1 | **Watch.** The cap is 1000 source lines. |", subRow), []string{"internal/cli is 1001 source lines, over its §6 cap of 1000"}},
		{"Keep with two caps", matrixDoc("| `cli` | 1 | **Keep.** The cap is 2000 source lines; the cap is 3000 source lines. |", subRow), []string{`row "cli" states 2 caps, want one`}},
		{"two caps", matrixDoc(cliRow, subRow, "| `redact` | 600 | **Trim.** The cap is 900 source lines; the old cap is 500 source lines. |"), []string{`row "redact" states 2 caps, want one`}},
		{"two equal caps", matrixDoc(cliRow, subRow, "| `redact` | 600 | **Trim.** cap is 900 source lines, cap is 900 source lines |"), []string{"states 2 caps"}},
		{"escaped pipe hides the cap", matrixDoc(cliRow, subRow, "| `redact` | 600 | **Trim.** a \\| b. The cap is 599 source lines. |"), []string{`table line (row "` + "`redact`" + `") has 4 cells, the header has 3`}},
		{"missing cell", matrixDoc(cliRow, subRow, "| `redact` | **Trim.** The cap is 599 source lines. |"), []string{"has 2 cells, the header has 3"}},
		{"capped package does not exist", matrixDoc(cliRow, subRow, "| `gone` | 1 | **Trim.** The cap is 10 source lines. |"), []string{`row "gone" caps a package that has no source`}},
		{"cap too large to read", matrixDoc(cliRow, subRow, "| `redact` | 600 | **Trim.** cap is 99999999999999999999 source lines |"), []string{"unreadable cap"}},
		{"Keep needs no cap", matrixDoc(cliRow, subRow, "| `redact` | 600 | **Keep.** |"), nil},
		{"Simplify mid-cell is not the decision", matrixDoc(cliRow, subRow, "| `redact` | 600 | **Keep.** Do not **Simplify** yet. |"), nil},
		{"rows without a package", matrixDoc(cliRow, subRow, "| presets (#7) | — | **Trim.** |", "| Agent loop | — | **Simplify.** |", "| `` | — | **Trim.** |"), nil},
		{"control bytes are quoted", matrixDoc(cliRow, subRow, "| `x\x1b[2J` | 1 | **Trim.** |"), []string{`row "x\x1b[2J"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, problems, found := matrixRows(tt.doc)
			if !found {
				t.Fatal(problems)
			}
			assertProblems(t, append(problems, matrixProblems(rows, sizes)...), tt.want...)
		})
	}
}

// A renamed or missing §6 heading fails rather than passes.
func TestMatrixRowsNeedsSection(t *testing.T) {
	for _, doc := range []string{"", "## 6. Maintainability\n| `cli` | **Keep.** |\n"} {
		_, problems, found := matrixRows(doc)
		if found || len(problems) != 1 || !strings.Contains(problems[0], "has no "+matrixHead) {
			t.Errorf("matrixRows(%q) = %q, found %v", doc, problems, found)
		}
	}
}

// Lines are counted per package as §6 measures them: code lines of own
// non-test .go files only, a missing final newline counts a line; tests,
// testdata, hidden directories and other files do not count; a subpackage
// is its own entry.
func TestPackageSourceLines(t *testing.T) {
	lines := func(n int) *fstest.MapFile { return &fstest.MapFile{Data: []byte(strings.Repeat("var x = 1\n", n))} }
	fsys := fstest.MapFS{
		"internal/a/a.go":               lines(4),
		"internal/a/b_windows.go":       {Data: []byte("var x = 1\nvar y = 2")},
		"internal/a/a_test.go":          lines(900),
		"internal/a/testdata/x.go":      lines(900),
		"internal/a/notes.md":           lines(900),
		"internal/a/sub/c.go":           lines(3),
		"internal/a/.wt/d.go":           lines(900),
		"internal/tools/budget/main.go": {Data: []byte("var x = 1\r\nvar y = 2\r\n")},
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

// A code line holds a token as go/scanner reads it (v0.11 review A1):
// blank lines, line comments, block comments and doc comments do not
// count, so prose never pushes a package over its cap; code before a
// comment, every line of a multi-line raw string and a line a block
// comment ends on with code after it do.
func TestCodeLines(t *testing.T) {
	tests := []struct {
		name, src string
		want      int
	}{
		{"empty", "", 0},
		{"blank lines", "\n\n  \t\n", 0},
		{"line comments", "// Package a does x.\n//\n// more prose\n", 0},
		{"block comment", "/*\nprose\nprose\n*/\n", 0},
		{"doc comment above code", "// F does x.\nfunc F() {}\n", 1},
		{"code before a comment", "var x = 1 // why\n", 1},
		{"code after a block comment", "/* a\nb */ var x = 1\n", 1},
		{"multi-line raw string", "var s = `a\n\n// not a comment\nb`\n", 4},
		{"CRLF and no final newline", "package a\r\n\r\nvar x = 1", 2},
		{"function", "package a\n\n// F is f.\nfunc F() int {\n\t// inside\n\treturn 1\n}\n", 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := codeLines("a.go", []byte(tt.src))
			if err != nil || got != tt.want {
				t.Errorf("codeLines = %d, %v; want %d", got, err, tt.want)
			}
		})
	}
	if _, err := codeLines("bad.go", []byte("var s = `unterminated\n")); err == nil {
		t.Error("codeLines counted a file the Go scanner cannot read")
	}
}

// A .go entry that is not a plain file, or a missing internal/, is an
// error, never a smaller count that could pass a cap.
func TestPackageSourceLinesFailsClosed(t *testing.T) {
	ok := &fstest.MapFile{Data: []byte("var x = 1\n")}
	tests := []struct {
		name string
		fsys fstest.MapFS
	}{
		{"no internal", fstest.MapFS{"docs/a.md": ok}},
		{"named pipe", fstest.MapFS{"internal/a/a.go": ok, "internal/a/p.go": {Mode: fs.ModeNamedPipe}}},
		{"symlink", fstest.MapFS{"internal/a/a.go": ok, "internal/a/l.go": {Mode: fs.ModeSymlink, Data: []byte("a.go")}}},
		{"oversized", fstest.MapFS{"internal/a/a.go": {Data: make([]byte, maxDocBytes+1)}}},
		{"unscannable", fstest.MapFS{"internal/a/a.go": {Data: []byte("var s = `open\n")}}},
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

// The live matrix meets every rule (TestRepoPasses runs every check), and
// the §6 rows of redact (#674), tools/budget (#677) and gateway (v0.13
// review A6) keep one cap each, the first two with a Simplify or Trim:
// matrixCheck is the only place that holds any of them, so no ratchet can
// be dropped by rewording its decision.
func TestCappedRowsKeepTheirCap(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(matrixFile)))
	if err != nil {
		t.Fatal(err)
	}
	rows, problems, found := matrixRows(string(data))
	if !found || len(problems) > 0 {
		t.Fatal(problems)
	}
	decisions := map[string]string{}
	for _, r := range rows {
		decisions[r.name] = r.decision
	}
	for _, name := range []string{"redact", "tools/budget", "gateway"} {
		d, ok := decisions[name]
		if !ok {
			t.Errorf("§6 has no %s row", name)
			continue
		}
		if name != "gateway" && !cappedVerdict.MatchString(d) || len(capStated.FindAllString(d, -1)) != 1 {
			t.Errorf("§6 %s row %q lost its decision or its one cap", name, d)
		}
	}
}
