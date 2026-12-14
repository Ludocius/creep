package cli

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/gitindex/gitindextest"
)

// treeOnceRepo writes files into a new repository and opens its root.
func treeOnceRepo(t testing.TB, files map[string]string) *os.Root {
	t.Helper()
	repo := t.TempDir()
	for name, content := range files {
		writeTreeFile(t, repo, name, content)
	}
	root, err := os.OpenRoot(repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	return root
}

// gapList is each gap as path:reason, in walk order.
func gapList(f repoFiles) []string {
	out := make([]string, 0, len(f.gaps))
	for _, g := range f.gaps {
		out = append(out, g.Path+":"+string(g.Reason))
	}
	return out
}

// TestWalkListsInstalledTreeOnce: with treeOnce (scan and estimate, #472,
// #476, ADR 0043) an ignored, untracked tree is one vendor_tree entry and
// is not walked; a tree that is not ignored, one that holds a tracked file
// and any tree under an index that disagrees with the working tree, or no
// index, are walked file by file (ADR 0039), so gitignoring a directory
// never hides tracked code.
func TestWalkListsInstalledTreeOnce(t *testing.T) {
	app := map[string]string{".gitignore": "node_modules/\nbuild/\n", "main.js": "require('x')\n"}
	with := func(extra map[string]string) map[string]string {
		out := map[string]string{}
		for _, m := range []map[string]string{app, extra} {
			for k, v := range m {
				out[k] = v
			}
		}
		return out
	}
	deps := with(map[string]string{"node_modules/a/index.js": "a\n", "node_modules/a/node_modules/b/b.js": "b\n"})
	nested := with(map[string]string{"web/app.js": "w\n", "web/node_modules/react/index.js": "r\n", "web/node_modules/.bin/react": "#!\n"})
	tracked := with(map[string]string{"build/keep.js": "k\n", "build/out.js": "o\n"})
	unignored := map[string]string{".gitignore": "dist/\n", "main.js": "m\n", "node_modules/a/index.js": "a\n"}
	tests := []struct {
		name      string
		files     map[string]string
		treeOnce  bool
		wantPaths []string
		wantGaps  []string
	}{
		{"root install listed once", withGitIndex(deps, []string{"node_modules"}), true,
			[]string{".gitignore", "main.js"}, []string{"node_modules:vendor_tree"}},
		{"nested install listed once", withGitIndex(nested, []string{"web/node_modules"}), true,
			[]string{".gitignore", "main.js", "web/app.js"}, []string{"web/node_modules:vendor_tree"}},
		{"ignored directory holding a tracked file is walked", withGitIndex(tracked, []string{"build/out.js"}), true,
			[]string{".gitignore", "build/keep.js", "build/out.js", "main.js"}, nil},
		{"directory no pattern ignores is walked", withGitIndex(unignored, []string{"node_modules"}), true,
			[]string{".gitignore", "main.js", "node_modules/a/index.js"}, nil},
		{"without treeOnce (reproduce) the install is walked file by file", withGitIndex(deps, []string{"node_modules"}), false,
			[]string{".gitignore", "main.js"}, []string{"node_modules/a/index.js:vendor", "node_modules/a/node_modules/b/b.js:vendor"}},
		{"index that disagrees walks the install file by file", disagreeingIndex(deps), true,
			[]string{".gitignore", "main.js"}, []string{"node_modules/a/index.js:vendor", "node_modules/a/node_modules/b/b.js:vendor"}},
		{"no index walks everything", deps, true,
			[]string{".gitignore", "main.js", "node_modules/a/index.js", "node_modules/a/node_modules/b/b.js"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := treeOnceRepo(t, tt.files)
			got, err := walkRepoWith(context.Background(), root, walkOptions{treeOnce: tt.treeOnce})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got.paths, tt.wantPaths) {
				t.Errorf("paths = %q, want %q", got.paths, tt.wantPaths)
			}
			if gaps := gapList(got); !slices.Equal(gaps, tt.wantGaps) {
				t.Errorf("gaps = %q, want %q", gaps, tt.wantGaps)
			}
		})
	}
}

// disagreeingIndex adds an index over the tracked files of files that
// records no size or time, so it disagrees with the working tree (a
// planted one): its vendor is weighed file by file (#380).
func disagreeingIndex(files map[string]string) map[string]string {
	out := map[string]string{gitIndexPath: string(gitindextest.Build(gitindextest.Spec{Version: 2, Paths: []string{".gitignore", "main.js"}}))}
	for k, v := range files {
		out[k] = v
	}
	return out
}

// TestWalkTreeOnceDoesNotEnterTheTree: the walk's cost is bounded by what
// is outside installs: the entries it visits do not grow with the files
// inside an ignored, untracked tree.
func TestWalkTreeOnceDoesNotEnterTheTree(t *testing.T) {
	for _, installed := range []int{1, 10, 500} {
		t.Run(fmt.Sprint(installed), func(t *testing.T) {
			files := map[string]string{".gitignore": "node_modules/\n", "main.js": "m\n", "src/a.js": "a\n"}
			for i := range installed {
				files[fmt.Sprintf("node_modules/p%d/node_modules/q/index.js", i)] = "x\n"
			}
			root := treeOnceRepo(t, withGitIndex(files, []string{"node_modules"}))
			var out bytes.Buffer
			p := startWalkProgress(&out, "creep estimate", 0, func() time.Time { return time.Time{} })
			if _, err := walkRepoWith(context.Background(), root, walkOptions{treeOnce: true, progress: p}); err != nil {
				t.Fatal(err)
			}
			if p.files != 3 || p.top != 2 { // .gitignore, main.js, src/a.js; node_modules, src (.git is skipped)
				t.Errorf("visited %d files and %d top-level directories, want 3 and 2", p.files, p.top)
			}
		})
	}
}

// TestWalkProgressCountsOnceAfterRewalk: vendor that leaves discovery no
// code makes the walk run again with nothing proven; the counts are those
// of that one walk, not the sum of both.
func TestWalkProgressCountsOnceAfterRewalk(t *testing.T) {
	tests := []struct {
		name      string
		files     map[string]string
		installed []string
		wantFiles int
		wantTops  int
	}{
		{"only vendor: rewalked", map[string]string{".gitignore": "node_modules/\n", "node_modules/a.js": "a\n", "node_modules/b/c.js": "c\n"}, []string{"node_modules"}, 3, 1},
		{"code beside vendor: one walk", map[string]string{".gitignore": "node_modules/\n", "main.js": "m\n", "node_modules/a.js": "a\n"}, []string{"node_modules"}, 2, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := treeOnceRepo(t, withGitIndex(tt.files, tt.installed))
			p := startWalkProgress(io.Discard, "creep estimate", 0, func() time.Time { return time.Time{} })
			if _, err := walkRepoWith(context.Background(), root, walkOptions{treeOnce: true, progress: p}); err != nil {
				t.Fatal(err)
			}
			if p.files != tt.wantFiles || p.top != tt.wantTops {
				t.Errorf("counted %d files and %d top-level directories, want %d and %d", p.files, p.top, tt.wantFiles, tt.wantTops)
			}
		})
	}
}

// TestWalkProgress: a line at most once per progressEvery, counts and
// positions only, never a name from the repository; nil prints nothing.
func TestWalkProgress(t *testing.T) {
	entries := []struct {
		rel string
		dir bool
	}{{".", true}, {"secret-dir", true}, {"secret-dir/a.js", false}, {"secret-dir/sub", true}, {"secret-dir/sub/b.js", false}, {"z.js", false}}
	tests := []struct {
		name      string
		step      time.Duration
		wantLines int
		wantLast  string
	}{
		{"quick walk prints nothing", time.Millisecond, 0, ""},
		{"just under the period prints nothing", progressEvery / 10, 0, ""},
		{"every entry past the period", progressEvery, len(entries), "creep estimate: walking, 3 files seen, top-level directory 1 of 1"},
		{"every other entry", progressEvery / 2, len(entries) / 2, "creep estimate: walking, 3 files seen, top-level directory 1 of 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var clock time.Time
			now := func() time.Time { clock = clock.Add(tt.step); return clock }
			var out bytes.Buffer
			p := startWalkProgress(&out, "creep estimate", 0, now)
			for _, e := range entries {
				p.entry(e.rel, e.dir)
			}
			lines := strings.Split(strings.TrimSpace(out.String()), "\n")
			if out.Len() == 0 {
				lines = nil
			}
			if len(lines) != tt.wantLines {
				t.Fatalf("%d lines, want %d:\n%s", len(lines), tt.wantLines, out.String())
			}
			if tt.wantLines > 0 && lines[len(lines)-1] != tt.wantLast {
				t.Errorf("last line %q, want %q", lines[len(lines)-1], tt.wantLast)
			}
			if strings.Contains(out.String(), "secret") || strings.Contains(out.String(), ".js") {
				t.Errorf("progress prints a repository name:\n%s", out.String())
			}
		})
	}
	var none *walkProgress
	none.entry("a.js", false)
	none.step("measuring")
}

// TestProgressOnlyOnTerminal: a pipe, a file or a buffer gets no progress,
// so captured and redirected output is unchanged.
func TestProgressOnlyOnTerminal(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	root := treeOnceRepo(t, map[string]string{"a.js": "a\n"})
	for name, stderr := range map[string]io.Writer{"buffer": &bytes.Buffer{}, "file": file, "pipe": w, "nil file": (*os.File)(nil)} {
		t.Run(name, func(t *testing.T) {
			if p := newWalkProgress(stderr, "creep estimate", root); p != nil {
				t.Errorf("progress on a %s", name)
			}
		})
	}
}

// TestEstimateListsInstallOnce runs creep estimate off a terminal on a
// repository with nested installs: each is one path listed, stdout keeps
// its format and stderr gets no progress line.
func TestEstimateListsInstallOnce(t *testing.T) {
	files := map[string]string{
		".gitignore": "node_modules/\n", "app.py": helloRoute,
		"node_modules/a/index.js": "a\n", "node_modules/a/node_modules/b/b.js": "b\n",
		"web/node_modules/c/c.js": "c\n",
	}
	cfg := scanRepo(t, withGitIndex(files, []string{"node_modules", "web/node_modules"}), "")
	code, out, errOut := runScanWith(offlineDeps(t, true), "estimate", "--config", cfg)
	if code != 0 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	want := "walk: 2 files, up to 2 source files go to discovery whole and redacted; 2 paths listed without reading (an ignored, untracked tree counts once)"
	if !strings.Contains(out, want) {
		t.Errorf("stdout lacks %q:\n%s", want, out)
	}
	if strings.Contains(errOut, "walking") || strings.Contains(errOut, "measuring tier") {
		t.Errorf("progress off a terminal:\n%s", errOut)
	}
}

// BenchmarkWalkInstalledTree weighs one walk of a repository of 50 tracked
// files beside an install of n files under an agreeing index: as creep scan
// walks (scanWalkOptions, the tree listed once, ADR 0043) its cost stays
// flat as n grows, bounded by the tracked files; walked file by file (the
// zero walkOptions, as before #476) it grows with n.
func BenchmarkWalkInstalledTree(b *testing.B) {
	for _, n := range []int{0, 2_000, 20_000} {
		files := map[string]string{".gitignore": "node_modules/\n"}
		for i := range 50 {
			files[fmt.Sprintf("src/f%d.js", i)] = "x\n"
		}
		for i := range n {
			files[fmt.Sprintf("node_modules/p%d/q/index%d.js", i/100, i%100)] = "x\n"
		}
		root := treeOnceRepo(b, withGitIndex(files, []string{"node_modules"}))
		for name, opts := range map[string]walkOptions{"scan": scanWalkOptions(io.Discard, "creep scan", root), "file by file": {}} {
			b.Run(fmt.Sprintf("install %d, %s", n, name), func(b *testing.B) {
				for b.Loop() {
					if _, err := walkRepoWith(context.Background(), root, opts); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
