package vendortree

import "io/fs"

// Tree reads the scanned repository. The caller confines every read to
// the scan root, never blocks on a FIFO and returns an os.Root panic as an
// error, so this package only decides and never opens a path itself.
type Tree interface {
	// ReadFile reads the regular file name whole, refusing one over limit
	// bytes.
	ReadFile(name string, limit int64) ([]byte, error)
	// ReadFileNoFollow is ReadFile that refuses a final link (a symbolic
	// link, a junction or another reparse point) instead of following it;
	// a missing name returns an error matching fs.ErrNotExist.
	ReadFileNoFollow(name string, limit int64) ([]byte, error)
	// ReadHead reads at most n bytes from the start of the regular file
	// name.
	ReadHead(name string, n int64) ([]byte, error)
	Lstat(name string) (fs.FileInfo, error)
	Stat(name string) (fs.FileInfo, error)
}
