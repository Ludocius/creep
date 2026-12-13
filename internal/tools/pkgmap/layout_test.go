package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseLayout(t *testing.T) {
	tests := []struct {
		name    string
		text    string
		want    []layoutRow
		wantErr []string
	}{
		{name: "rows, comments and blank lines", text: "# rows\n\ndocs Docs.\r\ncmd\tEntry  points.\n",
			want: []layoutRow{{path: "docs", purpose: "Docs."}, {path: "cmd", purpose: "Entry  points."}}},
		{name: "duplicate", text: "docs A.\ndocs B.\n", wantErr: []string{"layout row docs is duplicated"}},
		{name: "no purpose", text: "docs\n", wantErr: []string{"layout row docs has no purpose"}},
		{name: "every bad row at once", text: "a\nb B.\nb B.\n", wantErr: []string{"a has no purpose", "b is duplicated"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseLayout(tt.text)
			assertErrs(t, err, tt.wantErr)
			if tt.wantErr == nil && !slices.Equal(got, tt.want) {
				t.Errorf("rows = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCheckLayout(t *testing.T) {
	fsys := fstest.MapFS{
		"docs/adr/0001.md":          {},
		"internal/a/prompts/s.txt":  {},
		"internal/b/prompts/s.txt":  {},
		"internal/c/notes":          {},
		"internal/a/testdata/x.txt": {},
		"README.md":                 {},
	}
	row := func(paths ...string) []layoutRow {
		var rows []layoutRow
		for _, p := range paths {
			rows = append(rows, layoutRow{path: p, purpose: "P."})
		}
		return rows
	}
	tests := []struct {
		name    string
		rows    []layoutRow
		tracked []string
		wantErr []string
	}{
		{name: "every tracked directory listed", rows: row("docs", "docs/adr", "internal"), tracked: []string{"docs", "internal"}},
		{name: "missing tracked directory", rows: row("docs"), tracked: []string{"docs", "internal"}, wantErr: []string{"tracked directory internal has no layout row"}},
		{name: "stale row", rows: row("docs", "schema"), tracked: []string{"docs"}, wantErr: []string{"layout row schema names no directory"}},
		{name: "row names a file", rows: row("README.md"), wantErr: []string{"README.md: README.md is not a directory"}},
		{name: "glob matches directories", rows: row("internal/*/prompts", "internal/*/testdata")},
		{name: "glob matches a file", rows: row("internal/*/notes"), wantErr: []string{"internal/c/notes is not a directory"}},
		{name: "glob matches nothing", rows: row("internal/*/replay"), wantErr: []string{"internal/*/replay matches no directory"}},
		{name: "glob outside internal", rows: row("docs/*"), wantErr: []string{"only internal/*/<dir> may use a wildcard"}},
		{name: "glob in the folder name", rows: row("internal/*/pro*"), wantErr: []string{"only internal/*/<dir>"}},
		{name: "glob with nothing after it", rows: row("internal/*/"), wantErr: []string{"want a slash-separated path"}},
		{name: "bracket glob", rows: row("internal/[ab]/prompts"), wantErr: []string{"only internal/*/<dir>"}},
		{name: "backslash", rows: row(`internal\a`), wantErr: []string{"only internal/*/<dir>"}},
		{name: "path outside the repository", rows: row("../docs", "/docs", "."), wantErr: []string{`"../docs"`, `"/docs"`, `"."`}},
		{name: "every problem at once", rows: row("gone", "docs/*"), tracked: []string{"cmd"}, wantErr: []string{"gone names no", "docs/*", "cmd has no"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertErrs(t, checkLayout(fsys, tt.rows, tt.tracked), tt.wantErr)
		})
	}
}

func assertErrs(t *testing.T, err error, want []string) {
	t.Helper()
	if want == nil {
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		return
	}
	if err == nil {
		t.Fatalf("err = nil, want %q", want)
	}
	for _, w := range want {
		if !strings.Contains(err.Error(), w) {
			t.Errorf("err = %v, want it to contain %q", err, w)
		}
	}
}

func TestTopDirs(t *testing.T) {
	tests := []struct {
		name string
		out  string
		want []string
	}{
		{name: "empty", out: ""},
		{name: "root files only", out: "README.md\x00go.mod\x00"},
		{name: "sorted and unique", out: "internal/b/x.go\x00.github/w.yml\x00internal/a/y.go\x00Casks/c.rb\x00", want: []string{".github", "Casks", "internal"}},
		{name: "name with a space and a newline", out: "my dir/a\x00odd\nname/b\x00", want: []string{"my dir", "odd\nname"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := topDirs([]byte(tt.out)); !slices.Equal(got, tt.want) {
				t.Errorf("topDirs = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestRenderLayout(t *testing.T) {
	var b strings.Builder
	renderLayout(&b, []layoutRow{
		{path: "internal/*/prompts", purpose: "Prompts."},
		{path: "docs", purpose: "A | pipe\nand line."},
		{path: ".github", purpose: "CI."},
	})
	want := layoutHeader +
		"| [`.github`](../.github) | CI. |\n" +
		"| [`docs`](../docs) | A \\| pipe and line. |\n" +
		"| `internal/*/prompts` | Prompts. |\n"
	if b.String() != want {
		t.Errorf("layout:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestWithoutGitVars(t *testing.T) {
	tests := []struct {
		name string
		env  []string
		want []string
	}{
		{name: "none", env: []string{"PATH=/bin", "HOME=/h"}, want: []string{"PATH=/bin", "HOME=/h"}},
		{name: "every GIT_ variable", env: []string{"GIT_DIR=/r/.git", "PATH=/bin", "GIT_INDEX_FILE=/r/.git/index", "GIT_WORK_TREE=/r"}, want: []string{"PATH=/bin"}},
		{name: "Windows case", env: []string{"git_dir=/r/.git", "Git_Index_File=x", "PATH=/bin"}, want: []string{"PATH=/bin"}},
		{name: "GIT without underscore kept", env: []string{"GITHUB_TOKEN=t", "MYGIT_DIR=x"}, want: []string{"GITHUB_TOKEN=t", "MYGIT_DIR=x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := slices.Clone(tt.env)
			if got := withoutGitVars(env); !slices.Equal(got, tt.want) {
				t.Errorf("withoutGitVars = %q, want %q", got, tt.want)
			}
			if !slices.Equal(env, tt.env) {
				t.Error("withoutGitVars changed its input")
			}
		})
	}
}

// TestFixtureGitIgnoresHookEnv pins that a hook's GIT_DIR and
// GIT_INDEX_FILE never reach the fixture's git: it must write the fixture's
// own index, not the one the variables name.
func TestFixtureGitIgnoresHookEnv(t *testing.T) {
	decoy := t.TempDir()
	t.Setenv("GIT_DIR", filepath.Join(decoy, "git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(decoy, "index"))
	root := writeModule(t, map[string]string{"internal/a/doc.go": docGo("a")})
	if _, err := os.Stat(filepath.Join(root, ".git", "index")); err != nil {
		t.Errorf("fixture index: %v", err)
	}
	if entries, err := os.ReadDir(decoy); err != nil || len(entries) != 0 {
		t.Errorf("git wrote where the hook variables point: %v, %v", entries, err)
	}
}

// TestGenerateChecksLayout runs the layout check against a real git index:
// only tracked directories need a row, and a bad layout fails the run
// without writing the map.
func TestGenerateChecksLayout(t *testing.T) {
	t.Parallel()
	base := map[string]string{"internal/a/doc.go": docGo("a")}
	tests := []struct {
		name    string
		layout  string
		extra   func(t *testing.T, root string)
		wantErr string
	}{
		{name: "untracked directory needs no row", layout: "docs D.\ninternal I.\n", extra: func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "bin", "creep"), "x")
		}},
		{name: "tracked directory without a row", layout: "docs D.\ninternal I.\n", extra: func(t *testing.T, root string) {
			writeFile(t, filepath.Join(root, "action", "x.sh"), "x")
			git(t, root, "add", "action")
		}, wantErr: "tracked directory action has no layout row"},
		{name: "stale row", layout: "docs D.\ninternal I.\nschema S.\n", wantErr: "layout row schema names no directory"},
		{name: "duplicate row", layout: "docs D.\ninternal I.\ndocs E.\n", wantErr: "layout row docs is duplicated"},
		{name: "no layout file", wantErr: "read layout rows"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"layout.txt": tt.layout}
			for k, v := range base {
				files[k] = v
			}
			root := writeModule(t, files)
			if tt.layout == "" {
				if err := os.Remove(filepath.Join(root, "layout.txt")); err != nil {
					t.Fatal(err)
				}
			}
			if tt.extra != nil {
				tt.extra(t, root)
			}
			var out bytes.Buffer
			code := run(fixtureConfig(root), &out)
			if tt.wantErr == "" {
				if code != 0 {
					t.Fatalf("run = %d: %s", code, out.String())
				}
				return
			}
			if code != 2 || !strings.Contains(out.String(), tt.wantErr) {
				t.Fatalf("run = %d, %q; want 2 and %q", code, out.String(), tt.wantErr)
			}
			if _, err := os.Stat(filepath.Join(root, "docs", "map.md")); err == nil {
				t.Error("a failed run wrote the map")
			}
		})
	}
}
