package gateway

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
)

// errNetworkPath means a PATH entry or link target names a device or a
// UNC share. It is refused before any stat, because on Windows a stat of
// \\host\share opens an SMB session to that host (#487).
var errNetworkPath = errors.New("device or network path")

// programFS holds the filesystem calls that resolve a program, so a test
// can prove a device or UNC path is never stat'ed. osProgramFS is the
// real one.
type programFS struct {
	path     string                            // the PATH list
	find     func(string) (string, error)      // exec.LookPath of a path with a separator
	lstat    func(string) (fs.FileInfo, error) // os.Lstat
	readlink func(string) (string, error)      // os.Readlink
}

func osProgramFS() programFS {
	return programFS{path: os.Getenv("PATH"), find: exec.LookPath, lstat: os.Lstat, readlink: os.Readlink}
}

// lookPath finds name as exec.LookPath does, but walks PATH itself so a
// device or UNC entry is skipped before anything in it is stat'ed. An
// absolute name is looked up directly. A match in a relative or empty
// entry returns exec.ErrDot, as Go's lookup does; unlike Go on Windows,
// the current directory is never searched implicitly.
func (pfs programFS) lookPath(name string) (string, error) {
	if filepath.IsAbs(stripVerbatim(name)) {
		return pfs.find(name)
	}
	for _, dir := range filepath.SplitList(pfs.path) {
		if isDeviceOrUNC(dir) {
			continue
		}
		if dir == "" {
			dir = "."
		}
		found, err := pfs.find(dir + string(filepath.Separator) + name)
		if err != nil {
			continue
		}
		if !filepath.IsAbs(dir) {
			return "", fmt.Errorf("%s in %s: %w", name, dir, exec.ErrDot)
		}
		return found, nil
	}
	return "", exec.ErrNotFound
}
