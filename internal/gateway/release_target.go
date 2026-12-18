package gateway

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// ErrUnsafeTarget means creep update must not replace the binary: it, its
// directory or a directory above it is a link, not the user's, or open to
// writes by others (threat model U3).
var ErrUnsafeTarget = errors.New("update target is not private to this user")

// CheckReleaseTarget is creep update's guard on the binary it would
// replace, the C2 checks of the model run directory applied to an
// installed program: exe (already resolved through links) must be a
// regular file of this user that group and others cannot write, its
// directory the same, and every directory above it up to home (or the
// volume root when exe is not under home) a real directory that others
// cannot write. Another local user who could write any of them could swap
// the binary between verification and replace. On Windows, where modes do
// not express ACLs, only links and junctions are checked.
func CheckReleaseTarget(exe string) error {
	home, err := userHomeDir()
	if err != nil || !filepath.IsAbs(home) || !filepath.IsAbs(exe) {
		return fmt.Errorf("%q: no absolute home or binary path: %w", exe, ErrUnsafeTarget)
	}
	if err := checkTarget(exe, false, 0o022, true); err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	if err := checkTarget(dir, true, 0o022, true); err != nil {
		return err
	}
	for d := dir; !samePath(d, filepath.Clean(home)) && filepath.Dir(d) != d; {
		d = filepath.Dir(d)
		if err := checkTarget(d, true, 0o002, false); err != nil {
			return err
		}
	}
	return nil
}

// checkTarget refuses a link, the wrong kind of entry, mode bits in mask
// and, when owned is set, another user's entry.
func checkTarget(path string, dir bool, mask fs.FileMode, owned bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("update target: %w", err)
	}
	kind := info.Mode().IsRegular()
	if dir {
		kind = info.IsDir()
	}
	if info.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 || !kind {
		return fmt.Errorf("%q is a link or not a %s: %w", path, map[bool]string{true: "directory", false: "file"}[dir], ErrUnsafeTarget)
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	if info.Mode().Perm()&mask != 0 {
		return fmt.Errorf("%q has mode %v: %w", path, info.Mode().Perm(), ErrUnsafeTarget)
	}
	if owned && !ownedBySelf(info) {
		return fmt.Errorf("%q is owned by another user: %w", path, ErrUnsafeTarget)
	}
	return nil
}
