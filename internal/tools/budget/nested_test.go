package main

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

const gitdirPointer = "gitdir: /elsewhere/.git/worktrees/agent\n"

// TestNestedWorktreeDoesNotAffectBudget writes a repo whose nested agent
// worktree breaks every walked rule, next to product code that tries to hide
// behind a planted .git or a committable go.mod. Only the worktree is skipped.
func TestNestedWorktreeDoesNotAffectBudget(t *testing.T) {
	const wt = ".claude/worktrees/agent/"
	root := writeTree(t, map[string]string{
		"go.mod":                     "module example.com/m\n\ngo 1.24\n",
		"internal/a/a.go":            "package a\n",
		wt + ".git":                  gitdirPointer,
		wt + "go.mod":                "module example.com/m\n\ngo 1.24\n",
		wt + "internal/x/x.go":       "package x\nimport _ \"net/http\"\n",
		wt + "internal/x/x_amd64.s":  "TEXT f(SB)\n",
		wt + "tools/action.yml":      "    - uses: actions/checkout@v7\n",
		"internal/planted/.git":      gitdirPointer,
		"internal/planted/p.go":      "package planted\nimport _ \"net/http\"\n",
		"internal/planted/p_amd64.s": "TEXT f(SB)\n",
		"sub/go.mod":                 "module example.com/sub\n\ngo 1.24\n",
		"sub/action.yml":             "    - uses: evil/action@main\n",
	})
	fsys := os.DirFS(root)

	files, err := collectSources(fsys, testMod)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Name)
	}
	if want := []string{"internal/a/a.go", "internal/planted/p.go"}; !reflect.DeepEqual(names, want) {
		t.Errorf("collectSources walked %q, want %q", names, want)
	}

	foreign, err := walkForeignFiles(fsys)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"internal/planted/p_amd64.s"}; !reflect.DeepEqual(foreign, want) {
		t.Errorf("walkForeignFiles = %q, want %q", foreign, want)
	}

	workflows, err := workflowProblems(config{root: root})
	if err != nil {
		t.Fatal(err)
	}
	assertMentions(t, workflows, []string{"sub/action.yml"})
	for _, p := range workflows {
		if strings.Contains(p, ".claude") {
			t.Errorf("worktree workflow reported: %q", p)
		}
	}
}
