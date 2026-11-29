package cli

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sneakercreepers/creep/internal/vendortree"
)

// The git files the walk's vendor proof reads, for tests that plant them.
const (
	gitIndexPath   = vendortree.IndexPath
	gitExcludePath = vendortree.ExcludePath
)

func writeTreeFile(t testing.TB, repo, name, content string) {
	t.Helper()
	path := filepath.Join(repo, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func openProofs(t *testing.T, repo string) *vendortree.Proofs {
	t.Helper()
	root, err := os.OpenRoot(repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return vendortree.New(context.Background(), scanTree{root})
}
