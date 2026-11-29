package vendortree

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

var (
	errTooLarge   = errors.New("file too large")
	errNotRegular = errors.New("not a regular file")
)

// rootTree is a plain Tree over an os.Root for tests; the scan's own one
// (cli) also refuses FIFOs and recovers os.Root panics.
type rootTree struct{ *os.Root }

func (r rootTree) ReadFile(name string, limit int64) ([]byte, error) {
	data, err := r.Root.ReadFile(name)
	if err == nil && int64(len(data)) > limit {
		return nil, errTooLarge
	}
	return data, err
}

func (r rootTree) ReadFileNoFollow(name string, limit int64) ([]byte, error) {
	info, err := r.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegular
	}
	return r.ReadFile(name, limit)
}

func (r rootTree) ReadHead(name string, n int64) ([]byte, error) {
	f, err := r.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n))
}

func openTree(tb testing.TB, repo string) rootTree {
	tb.Helper()
	root, err := os.OpenRoot(repo)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { root.Close() })
	return rootTree{root}
}

func openProofs(t *testing.T, repo string) *Proofs {
	t.Helper()
	return New(context.Background(), openTree(t, repo))
}

func mkdirTree(tb testing.TB, repo, name string) {
	tb.Helper()
	if err := os.MkdirAll(filepath.Join(repo, filepath.FromSlash(name)), 0o700); err != nil {
		tb.Fatal(err)
	}
}

func writeTreeFile(tb testing.TB, repo, name, content string) {
	tb.Helper()
	path := filepath.Join(repo, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		tb.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		tb.Fatal(err)
	}
}
