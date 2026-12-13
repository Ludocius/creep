package repofile

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
)

// The lookup errors. ErrRelativePath is exec.ErrDot's rule; this package
// may not import os/exec (make budget), so it has its own.
var (
	ErrNotFound     = errors.New("not found on PATH")
	ErrRelativePath = errors.New("found in a relative PATH entry or the current directory")
)

// LookPath finds name on path as the OS would and returns its final path
// (links and junctions resolved, \\?\ removed). It walks PATH itself
// instead of using exec.LookPath, which stats every entry: a device or UNC
// entry, a candidate that joins to one (an entry of \ or / joins to
// \\name), or a link or junction to one is skipped before it is stat'ed,
// because on Windows that stat alone opens an SMB session to the host
// (#527, as #487 for the gateway). The first match decides: one in a
// relative entry, an empty entry or, on Windows, the current directory
// (searched first) returns ErrRelativePath rather than a later match.
func LookPath(name, path, pathExt string) (string, error) {
	return OSPathFS().LookPath(name, path, pathExt)
}

// LookPath is the package function LookPath through pfs.
func (pfs PathFS) LookPath(name, path, pathExt string) (string, error) {
	for _, dir := range pathDirs(path) {
		for _, file := range candidateNames(name, pathExt) {
			final, ok := pfs.executable(dir, file)
			if !ok {
				continue
			}
			if !filepath.IsAbs(dir) {
				return "", fmt.Errorf("%s in %q: %w", name, dir, ErrRelativePath)
			}
			return final, nil
		}
	}
	return "", fmt.Errorf("%s: %w", name, ErrNotFound)
}

// executable resolves file in the PATH entry dir to its final path, then
// reports that path when it is a file the OS would run: any regular file
// on Windows, where PATHEXT decides, one with any execute bit elsewhere.
// exec.LookPath asks the kernel (faccessat X_OK) whether this user may run
// it; this package may not import syscall, so a file only another user may
// run counts as found here and then fails to start (ADR 0016, #527).
// Only finalPath's Lstat and Readlink touch anything before the Stat of
// the final, local path.
func (pfs PathFS) executable(dir, file string) (string, bool) {
	if isDeviceOrUNC(dir) || isDeviceOrUNC(dir+string(filepath.Separator)+file) {
		return "", false
	}
	abs, err := filepath.Abs(filepath.Join(dir, file))
	if err != nil {
		return "", false
	}
	final, err := pfs.finalPath(abs)
	if err != nil {
		return "", false
	}
	info, err := pfs.Stat(final)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	return final, runtime.GOOS == "windows" || info.Mode().Perm()&0o111 != 0
}

// pathDirs lists the directories searched, in order. An empty entry means
// the current directory, and Windows searches the current directory first.
func pathDirs(path string) []string {
	dirs := filepath.SplitList(path)
	for i, d := range dirs {
		if d == "" {
			dirs[i] = "."
		}
	}
	if runtime.GOOS == "windows" {
		dirs = append([]string{"."}, dirs...)
	}
	return dirs
}

// candidateNames is name plus each PATHEXT extension on Windows, or name
// alone elsewhere.
func candidateNames(name, pathExt string) []string {
	if runtime.GOOS != "windows" {
		return []string{name}
	}
	if pathExt == "" {
		pathExt = ".COM;.EXE;.BAT;.CMD"
	}
	var out []string
	for _, ext := range strings.Split(pathExt, ";") {
		if ext == "" {
			continue
		}
		if !strings.HasPrefix(ext, ".") {
			ext = "." + ext // as exec.LookPath does
		}
		out = append(out, name+strings.ToLower(ext))
	}
	return out
}
