package main

import (
	"bytes"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func lines(n int) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte(strings.Repeat("x\n", n))}
}

// assertMentions fails unless problems match want one for one, in order.
func assertMentions(t *testing.T, problems, want []string) {
	t.Helper()
	if len(problems) != len(want) {
		t.Fatalf("problems = %q, want %d matching %q", problems, len(want), want)
	}
	for i := range want {
		if !strings.Contains(problems[i], want[i]) {
			t.Errorf("problem %d = %q, want it to mention %q", i, problems[i], want[i])
		}
	}
}

// The file cap holds for every .go file, including ones the current
// platform never builds, and skips only what the go command never builds
// here: testdata, .git, the root build outputs and vendor tree, and nested
// checkouts of other modules (a .git alone hides nothing).
func TestGoFileProblems(t *testing.T) {
	tests := []struct {
		name  string
		files fstest.MapFS
		want  []string
	}{
		{"at the cap", fstest.MapFS{"p/ok.go": lines(400)}, nil},
		{"one over", fstest.MapFS{"p/a.go": lines(401)}, []string{"p/a.go is 401 lines, cap is 400"}},
		{"build-tagged file", fstest.MapFS{"p/big_plan9.go": lines(403)}, []string{"p/big_plan9.go is 403 lines"}},
		{"test file without final newline", fstest.MapFS{"p/x_test.go": {Data: []byte(strings.Repeat("x\n", 400) + "x")}}, []string{"p/x_test.go is 401 lines"}},
		{"testdata anywhere", fstest.MapFS{"p/testdata/huge.go": lines(900), "testdata/a.go": lines(900)}, nil},
		{"root outputs and vendor", fstest.MapFS{"bin/a.go": lines(900), "dist/a.go": lines(900), "vendor/a.go": lines(900)}, nil},
		{"nested bin is checked", fstest.MapFS{"internal/bin/a.go": lines(401)}, []string{"internal/bin/a.go is 401 lines"}},
		{"nested checkout", fstest.MapFS{"w/.git": lines(1), "w/go.mod": lines(1), "w/a.go": lines(900)}, nil},
		{"a .git alone hides nothing", fstest.MapFS{"w/.git": lines(1), "w/a.go": lines(401)}, []string{"w/a.go is 401 lines"}},
		{"named pipe", fstest.MapFS{"p/a.go": {Mode: fs.ModeNamedPipe}}, []string{"p/a.go is not a regular file"}},
		{"other extensions", fstest.MapFS{"p/a.txt": lines(900)}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := goFileProblems(tt.files)
			if err != nil {
				t.Fatal(err)
			}
			assertMentions(t, got, tt.want)
		})
	}
}

// The file cap holds for the CI shell scripts (#680) and workflows (A11):
// one line over fails, in each directory; files elsewhere or nested deeper
// are not CI steps this cap covers; a match that is not a regular file
// fails unread.
func TestScriptProblems(t *testing.T) {
	tests := []struct {
		name  string
		files fstest.MapFS
		want  []string
	}{
		{"none", fstest.MapFS{}, nil},
		{"at the cap", fstest.MapFS{".github/scripts/a.sh": lines(400), "action/b.sh": lines(400), ".github/workflows/c.yml": lines(400)}, nil},
		{"one over in scripts", fstest.MapFS{".github/scripts/a.sh": lines(401)}, []string{".github/scripts/a.sh is 401 lines, cap is 400"}},
		{"one over in action", fstest.MapFS{"action/b.sh": lines(401)}, []string{"action/b.sh is 401 lines, cap is 400"}},
		{"one over in workflows", fstest.MapFS{".github/workflows/c.yml": lines(401)}, []string{".github/workflows/c.yml is 401 lines, cap is 400"}},
		{"no final newline", fstest.MapFS{"action/b.sh": {Data: []byte(strings.Repeat("echo\n", 400) + "exit")}}, []string{"action/b.sh is 401 lines"}},
		{"outside the CI dirs", fstest.MapFS{"website/tapes/a.sh": lines(900), ".github/scripts/sub/a.sh": lines(900), "action.yml": lines(900)}, nil},
		{"other extensions", fstest.MapFS{".github/scripts/a.bash": lines(900), "action/a.yml": lines(900), ".github/workflows/a.md": lines(900)}, nil},
		{"named pipe", fstest.MapFS{".github/scripts/a.sh": {Mode: fs.ModeNamedPipe}}, []string{".github/scripts/a.sh is not a regular file"}},
		{"symlink", fstest.MapFS{"action/b.sh": {Mode: fs.ModeSymlink, Data: []byte("x.sh")}, "action/x.sh": lines(1)}, []string{"action/b.sh is not a regular file"}},
		{"directory", fstest.MapFS{".github/workflows/c.yml/d": lines(1)}, []string{".github/workflows/c.yml is not a regular file"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := scriptProblems(tt.files)
			if err != nil {
				t.Fatal(err)
			}
			assertMentions(t, got, tt.want)
		})
	}
}

// README.md stays a front page: at the cap passes, one line over fails,
// CRLF and a missing final newline count the same lines, a link is never
// read, and a missing README is an error, not a pass.
func TestReadmeProblems(t *testing.T) {
	text := func(n int, eol string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(strings.Repeat("x"+eol, n))}
	}
	tests := []struct {
		name    string
		readme  *fstest.MapFile
		want    []string
		wantErr bool
	}{
		{"empty", &fstest.MapFile{}, nil, false},
		{"at the cap", text(maxReadmeLines, "\n"), nil, false},
		{"one over", text(maxReadmeLines+1, "\n"), []string{"README.md is 161 lines, cap is 160"}, false},
		{"one over with CRLF", text(maxReadmeLines+1, "\r\n"), []string{"README.md is 161 lines"}, false},
		{"last line without newline", &fstest.MapFile{Data: []byte(strings.Repeat("x\n", maxReadmeLines) + "tail")}, []string{"README.md is 161 lines"}, false},
		{"blank lines count", &fstest.MapFile{Data: []byte(strings.Repeat("\n", maxReadmeLines+1))}, []string{"README.md is 161 lines"}, false},
		{"symlink", &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte("x.md")}, []string{"README.md is not a regular file"}, false},
		{"missing", nil, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := fstest.MapFS{}
			if tt.readme != nil {
				files["README.md"] = tt.readme
			}
			got, err := readmeProblems(files)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			assertMentions(t, got, tt.want)
		})
	}
}

// run runs every cap, so `make budget` fails on each kind of long file, and
// a check that cannot run exits 2, not 0.
func TestRunRunsEveryCap(t *testing.T) {
	tests := []struct {
		name  string
		files fstest.MapFS
		code  int
		want  []string
	}{
		{"all within", fstest.MapFS{"README.md": lines(1), "p/a.go": lines(1)}, 0, []string{"filecaps: ok"}},
		{"each over", fstest.MapFS{"README.md": lines(161), "p/a.go": lines(401), "action/a.sh": lines(401)}, 1,
			[]string{"p/a.go is 401 lines", "action/a.sh is 401 lines", "README.md is 161 lines"}},
		{"no README", fstest.MapFS{"p/a.go": lines(1)}, 2, []string{"read README.md"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			if code := run(tt.files, &out); code != tt.code {
				t.Fatalf("run = %d, want %d:\n%s", code, tt.code, out.String())
			}
			for _, w := range tt.want {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output lacks %q:\n%s", w, out.String())
				}
			}
		})
	}
}

// The caps hold on this repository.
func TestRepoPasses(t *testing.T) {
	var out bytes.Buffer
	if code := run(os.DirFS("../../.."), &out); code != 0 {
		t.Fatalf("run = %d:\n%s", code, out.String())
	}
}

// The caps only hold if `make budget`, which make check and the required
// budget job run, runs this command.
func TestMakeBudgetRunsFilecaps(t *testing.T) {
	data, err := os.ReadFile("../../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	target := regexp.MustCompile(`(?m)^budget:\r?\n((?:\t.*\r?\n)+)`).FindSubmatch(data)
	if target == nil || !regexp.MustCompile(`(?m)^\tgo run \./internal/tools/filecaps\r?$`).Match(target[1]) {
		t.Error("Makefile: budget does not run ./internal/tools/filecaps")
	}
}
