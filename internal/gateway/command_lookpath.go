package gateway

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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

// nameSeparators are the characters a bare program name may not hold. On
// Windows a colon makes a drive-relative path (C:cli.exe) or names an
// alternate data stream, so it is refused with the slashes.
func nameSeparators() string {
	if runtime.GOOS == "windows" {
		return `/\:`
	}
	return `/\`
}

// lookPath finds name as exec.LookPath does, but walks PATH itself. Each
// directory, and the parent of an absolute name, is resolved with
// finalPath first, so a device or UNC entry, or a link or junction to one,
// is skipped before anything in it is stat'ed; find then only stats the
// program in a final local directory. A match in a relative entry returns
// exec.ErrDot, as Go's lookup does. An empty entry counts as the current
// directory, as Go does on Unix (Go on Windows skips it), and unlike Go on
// Windows the current directory is never searched implicitly.
func (pfs programFS) lookPath(name string) (string, error) {
	if filepath.IsAbs(stripVerbatim(name)) {
		return pfs.findUnder(filepath.Dir(name), filepath.Base(name))
	}
	for _, entry := range filepath.SplitList(pfs.path) {
		found, err := pfs.findIn(entry, name)
		if err != nil {
			continue
		}
		if !filepath.IsAbs(entry) {
			return "", fmt.Errorf("%s in %q: %w", name, entry, exec.ErrDot)
		}
		return found, nil
	}
	return "", exec.ErrNotFound
}

// findIn looks for name in one PATH entry. The entry is made absolute
// without a stat and resolved to its final path before find runs. The
// joined candidate is checked too: an entry of \ or / would otherwise
// join to \\name, a UNC host.
func (pfs programFS) findIn(entry, name string) (string, error) {
	if entry == "" {
		entry = "."
	}
	if isDeviceOrUNC(entry) || isDeviceOrUNC(entry+string(filepath.Separator)+name) {
		return "", fmt.Errorf("%q: %w", entry, errNetworkPath)
	}
	abs, err := filepath.Abs(entry)
	if err != nil {
		return "", err
	}
	return pfs.findUnder(abs, name)
}

// findUnder resolves the absolute directory dir to its final path, finds
// name there, and returns the match spelled under dir as written, so
// checkOutside can still tell that a link or junction led elsewhere.
func (pfs programFS) findUnder(dir, name string) (string, error) {
	final, err := pfs.finalPath(dir)
	if err != nil {
		return "", err
	}
	found, err := pfs.find(filepath.Join(final, name))
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(found)), nil
}
