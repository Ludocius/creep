package cli

import (
	"context"
	"io/fs"
	"os"

	"github.com/sneakercreepers/creep/internal/report"
	"github.com/sneakercreepers/creep/internal/vendortree"
)

// scanTree is how vendortree reads the scanned repository: confined to
// the root, never blocking on a FIFO (readInRoot), an os.Root panic
// returned as an error (recoverStat).
type scanTree struct{ root *os.Root }

func (s scanTree) ReadFile(name string, limit int64) ([]byte, error) {
	return readInRoot(s.root, name, limit)
}

func (s scanTree) ReadFileNoFollow(name string, limit int64) ([]byte, error) {
	return readInRootNoFollow(s.root, name, limit)
}

func (s scanTree) ReadHead(name string, n int64) ([]byte, error) {
	return readHeadInRoot(s.root, name, n)
}

func (s scanTree) Lstat(name string) (fs.FileInfo, error) { return recoverStat(s.root.Lstat)(name) }

func (s scanTree) Stat(name string) (fs.FileInfo, error) { return recoverStat(s.root.Stat)(name) }

// boundVendor lists every vendor file vendor_exceeds_read, a gap, when
// the bound is exceeded (vendortree.Weight.Exceeded): the files stay
// unread and listed, and the run is incomplete (exit 4) instead of
// complete behind them.
func boundVendor(ctx context.Context, root *os.Root, files repoFiles, weight vendortree.Weight) repoFiles {
	if !hasVendor(files.gaps) || !weight.Exceeded(ctx, scanTree{root}) {
		return files
	}
	for i, g := range files.gaps {
		if g.Reason == report.SkipVendor {
			files.gaps[i].Reason = report.SkipVendorExceedsRead
		}
	}
	return files
}
