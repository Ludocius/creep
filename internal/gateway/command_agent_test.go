package gateway

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Protection (#337): every run root holds the no-tools agent where agy looks
// for it, the first .agents/agents/ going up from the working directory and
// not past the .git stop file, so neither a missing nor a planted agent can
// stand in. The working directory itself stays empty: a file there would
// read as a tool use, which Exec refuses.
func TestRunRootHoldsNoToolsAgent(t *testing.T) {
	planted := t.TempDir()
	path := filepath.Join(planted, noToolsAgentPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\nname: "+NoToolsAgent+"\ntools: [run_command]\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(planted, "home")
	useDirs(t, filepath.Join(home, "cache"), home, nil)
	l := openLog(t, runDir(t))
	c := fakeCommand(t, "agentlookup", treeTimeout)
	r, err := l.Exec(context.Background(), c, commandCall(c, "x"))
	if err != nil {
		t.Fatal(err)
	}
	if string(r.Body) != noToolsAgentFile {
		t.Errorf("the CLI found %q, want creep's agent", r.Body)
	}
}

// The agent's whole point is in two keys: no listed tool, and none of the
// default ones, which agy adds unless told not to.
func TestNoToolsAgentHasNoTools(t *testing.T) {
	_, rest, _ := strings.Cut(noToolsAgentFile, "---\n")
	front, _, closed := strings.Cut(rest, "---\n")
	if !closed {
		t.Fatal("no front matter")
	}
	for _, want := range []string{"name: " + NoToolsAgent, "tools: []", "excludeDefaultComponents: true", "subagent: false"} {
		if !strings.Contains("\n"+front, "\n"+want+"\n") {
			t.Errorf("front matter lacks %q:\n%s", want, front)
		}
	}
}

// A root that cannot hold the agent runs nothing.
func TestNoToolsAgentWriteFails(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".agents"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeNoToolsAgent(root); err == nil {
		t.Error("no error with a file in the way")
	}
}
