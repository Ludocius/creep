package main

import (
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// stdComponent names the Go distribution, whose standard library and
// runtime every Go binary links.
const stdComponent = "Go standard library and runtime"

// maxLicenseBytes bounds one license file; the largest common license text,
// Apache-2.0, is about 11 KiB.
const maxLicenseBytes = 1 << 20

// licenseName matches the file names Go's module tooling treats as licenses
// (LICENSE, LICENSE-MIT, MIT-LICENSE.txt, COPYING.md…) plus NOTICE and
// PATENTS, which travel with a license; the extension list keeps source files
// such as license.go out.
var licenseName = regexp.MustCompile(`^(MIT-)?(LICEN[CS]E|COPYING|NOTICE|PATENTS)(-[A-Z0-9]+(\.[0-9]+)*)*(\.(TXT|MD|MARKDOWN|RST|MIT|CODE|DOCS))?$`)

func isLicenseName(name string) bool {
	return licenseName.MatchString(strings.ToUpper(name))
}

// component is the Go distribution or one module, with the directory its
// license files are found under.
type component struct{ name, root string }

// noticeFiles maps a component name to its license files: slash path
// relative to the component root → text.
type noticeFiles map[string]map[string]string

// componentOf returns the component a linked package belongs to; ok is false
// for creep's own packages, which LICENSE and NOTICE cover.
func componentOf(p linkedPackage) (c component, ok bool, err error) {
	switch {
	case p.Standard && p.Root == "":
		return c, false, fmt.Errorf("standard package %s has no GOROOT", p.ImportPath)
	case p.Standard:
		return component{stdComponent, p.Root}, true, nil
	case p.Module == nil:
		return c, false, fmt.Errorf("package %s belongs to no module", p.ImportPath)
	case p.Module.Main:
		return c, false, nil
	case p.Module.Dir == "":
		return c, false, fmt.Errorf("module %s is not in the module cache; run go mod download", p.Module.Path)
	}
	return component{p.Module.Path, p.Module.Dir}, true, nil
}

// collect reads the license files of every linked package's directory and
// of each directory above it up to its component root.
func collect(pkgs []linkedPackage) (noticeFiles, error) {
	files := noticeFiles{}
	read := map[string]bool{}
	for _, p := range pkgs {
		c, ok, err := componentOf(p)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if files[c.name] == nil {
			files[c.name] = map[string]string{}
		}
		if err := collectPackage(files[c.name], read, c, p); err != nil {
			return nil, err
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if !hasLicenseText(files[name]) {
			return nil, fmt.Errorf("%s has no license file", name)
		}
	}
	return files, nil
}

// licenseText matches the files that hold a license itself; NOTICE and
// PATENTS only travel with one, so they alone never cover a component.
var licenseText = regexp.MustCompile(`^(MIT-)?(LICEN[CS]E|COPYING)`)

func hasLicenseText(files map[string]string) bool {
	for p := range files {
		if licenseText.MatchString(strings.ToUpper(path.Base(p))) {
			return true
		}
	}
	return false
}

// collectPackage adds to dst the license files of p's directory and those
// above it, skipping directories already read.
func collectPackage(dst map[string]string, read map[string]bool, c component, p linkedPackage) error {
	dirs, err := dirsUpTo(c.root, p.Dir)
	if err != nil {
		return fmt.Errorf("package %s: %w", p.ImportPath, err)
	}
	for _, dir := range dirs {
		if read[dir] {
			continue
		}
		read[dir] = true
		if err := readLicenses(dst, c.root, dir); err != nil {
			return fmt.Errorf("%s: %w", c.name, err)
		}
	}
	return nil
}

// dirsUpTo returns dir and every directory above it up to root, which dir
// must be under.
func dirsUpTo(root, dir string) ([]string, error) {
	if dir == "" {
		return nil, fmt.Errorf("no directory")
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("directory %s is outside %s", dir, root)
	}
	dirs := []string{root}
	if rel == "." {
		return dirs, nil
	}
	parts := strings.Split(rel, string(filepath.Separator))
	for i := range parts {
		dirs = append(dirs, filepath.Join(root, filepath.Join(parts[:i+1]...)))
	}
	slices.Reverse(dirs)
	return dirs, nil
}

// readLicenses adds the license files directly in dir to dst.
func readLicenses(dst map[string]string, root, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("read licenses: %w", err)
	}
	for _, e := range entries {
		if !isLicenseName(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return fmt.Errorf("license %s: %w", path, err)
		}
		if !e.Type().IsRegular() {
			return fmt.Errorf("license %s is not a regular file; review it by hand", filepath.ToSlash(rel))
		}
		text, err := readText(path)
		if err != nil {
			return fmt.Errorf("license %s: %w", filepath.ToSlash(rel), err)
		}
		dst[filepath.ToSlash(rel)] = text
	}
	return nil
}

// readText reads a bounded license file with LF line endings and exactly one
// final newline, so a checkout's line endings never change the output.
func readText(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // G304: paths come from go list over the module cache and GOROOT
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxLicenseBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxLicenseBytes {
		return "", fmt.Errorf("larger than %d bytes", maxLicenseBytes)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimRight(text, "\n")
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("empty")
	}
	return text + "\n", nil
}
