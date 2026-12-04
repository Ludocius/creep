package codeowners

import (
	"errors"
	"fmt"
	"strings"
)

const (
	// Path is where GitHub reads the file.
	Path = ".github/CODEOWNERS"
	// SectionStart and SectionEnd are whole comment lines that open and close
	// the Security-sensitive section.
	SectionStart = "# Security-sensitive: start"
	SectionEnd   = "# Security-sensitive: end"
)

// Entry is one rule: its 1-based line and its path pattern.
type Entry struct {
	Line    int
	Pattern string
}

// Entries returns every rule of the file, comments and blank lines skipped.
func Entries(data []byte) []Entry {
	var entries []Entry
	for i, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		entries = append(entries, Entry{Line: i + 1, Pattern: fields[0]})
	}
	return entries
}

// Section returns the rules between the start and end comments. It fails
// when either comment is missing or repeated, when they are out of order,
// when the section is empty or when an entry is not a literal path.
func Section(data []byte) ([]Entry, error) {
	start, end, err := sectionBounds(strings.Split(string(data), "\n"))
	if err != nil {
		return nil, err
	}
	var section []Entry
	for _, e := range Entries(data) {
		if e.Line <= start || e.Line >= end {
			continue
		}
		if !literal(e.Pattern) {
			return nil, fmt.Errorf("%s:%d: %q is not a literal path", Path, e.Line, e.Pattern)
		}
		section = append(section, e)
	}
	if len(section) == 0 {
		return nil, errors.New(Path + ": the Security-sensitive section is empty")
	}
	return section, nil
}

// sectionBounds returns the 1-based lines of the start and end comments.
func sectionBounds(lines []string) (int, int, error) {
	var starts, ends []int
	for i, line := range lines {
		switch strings.TrimSpace(line) {
		case SectionStart:
			starts = append(starts, i+1)
		case SectionEnd:
			ends = append(ends, i+1)
		}
	}
	if len(starts) != 1 || len(ends) != 1 || starts[0] > ends[0] {
		return 0, 0, fmt.Errorf("%s: needs one %q line, then one %q line", Path, SectionStart, SectionEnd)
	}
	return starts[0], ends[0], nil
}

// literal refuses glob, negation and escape characters, and the bare `/`.
func literal(pattern string) bool {
	return strings.Trim(pattern, "/") != "" && !strings.ContainsAny(pattern, `*?[]!\`)
}

// Covers reports whether the rule applies to a repository-relative file
// path, with gitignore anchoring: a leading or inner slash anchors the
// pattern at the root, otherwise it names a file or directory at any depth;
// a trailing slash matches directories only. It assumes a literal pattern.
// Both sides are ASCII-folded: on a case-insensitive checkout `casks/` is
// the same file as `Casks/`, so a case change must not skip the section.
func (e Entry) Covers(file string) bool {
	file = asciiLower(file)
	dirOnly := strings.HasSuffix(e.Pattern, "/")
	p := asciiLower(strings.TrimSuffix(e.Pattern, "/"))
	if strings.Contains(p, "/") {
		p = strings.TrimPrefix(p, "/")
		return (!dirOnly && file == p) || strings.HasPrefix(file, p+"/")
	}
	segments := strings.Split(file, "/")
	for i, s := range segments {
		last := i == len(segments)-1
		if s == p && (!last || !dirOnly) {
			return true
		}
	}
	return false
}

func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// Package reports whether the rule names exactly the directory dir, so a
// parent or a sibling entry does not count as listing that package.
func (e Entry) Package(dir string) bool {
	return e.Pattern == "/"+dir+"/"
}
