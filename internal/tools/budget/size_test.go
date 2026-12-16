package main

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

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
