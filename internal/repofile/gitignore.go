package repofile

import (
	"path"
	"strings"
)

// GitIgnore holds the patterns of one .gitignore or info/exclude file, in
// git's gitignore syntax: "#" comments, "!" negation, a trailing "/" for
// directories only, a "/" at the start or in the middle anchoring the
// pattern to the file's directory, "*", "?", "[...]" within a name and
// "**" across directories. It names no tool, language or directory: the
// repository's own patterns decide (#366).
type GitIgnore struct {
	base  string // repo-relative directory the patterns apply under; "." is the root
	rules []ignoreRule
}

type ignoreRule struct {
	segs     []string // pattern names, "/"-separated; a run of "**" is one
	negate   bool
	dirOnly  bool
	anchored bool // matched from base; otherwise against the last name only
}

// ParseGitIgnore parses data, the patterns of a file in the repo-relative
// directory base. A pattern git would refuse (a bad character class)
// matches nothing.
func ParseGitIgnore(base string, data []byte) GitIgnore {
	g := GitIgnore{base: base}
	for _, line := range strings.Split(string(data), "\n") {
		if r, ok := parseIgnoreLine(strings.TrimSuffix(line, "\r")); ok {
			g.rules = append(g.rules, r)
		}
	}
	return g
}

// IgnoreSize is what matching against a GitIgnore can cost. One match of
// a path costs at most Names x (the path's depth + 1) name matches. A
// literal name stops at its first differing byte, but a wildcard name
// (holding *, ? or [) is rescanned at every position of the path name, a
// bracket class whole each time, so it costs its bytes times the path
// name's: a caller bounds the cost by every field, not by Rules alone.
type IgnoreSize struct {
	Rules         int // patterns
	Names         int // pattern names, a run of "**" counting once
	Bytes         int // bytes of every pattern name
	WildcardBytes int // bytes of the names holding *, ? or [ ("**" is matched by the walk, not rescanned)
	LongestName   int // bytes of the longest pattern name
}

// Add sums o into s, keeping the longest name.
func (s *IgnoreSize) Add(o IgnoreSize) {
	s.Rules += o.Rules
	s.Names += o.Names
	s.Bytes += o.Bytes
	s.WildcardBytes += o.WildcardBytes
	s.LongestName = max(s.LongestName, o.LongestName)
}

// Empty reports whether g holds no pattern.
func (g GitIgnore) Empty() bool { return len(g.rules) == 0 }

// Size is what matching against g can cost (IgnoreSize).
func (g GitIgnore) Size() IgnoreSize {
	s := IgnoreSize{Rules: len(g.rules)}
	for _, r := range g.rules {
		s.Names += len(r.segs)
		for _, name := range r.segs {
			s.Bytes += len(name)
			s.LongestName = max(s.LongestName, len(name))
			if name != "**" && strings.ContainsAny(name, "*?[") {
				s.WildcardBytes += len(name)
			}
		}
	}
	return s
}

func parseIgnoreLine(line string) (ignoreRule, bool) {
	line = trimUnescapedSpaces(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return ignoreRule{}, false
	}
	var r ignoreRule
	if strings.HasPrefix(line, "!") {
		r.negate, line = true, line[1:]
	} else if strings.HasPrefix(line, `\!`) || strings.HasPrefix(line, `\#`) {
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		r.dirOnly, line = true, strings.TrimSuffix(line, "/")
	}
	r.anchored = strings.Contains(line, "/")
	line = strings.TrimPrefix(line, "/")
	if line == "" {
		return ignoreRule{}, false
	}
	for _, s := range strings.Split(line, "/") {
		if s == "**" && len(r.segs) > 0 && r.segs[len(r.segs)-1] == "**" {
			continue
		}
		s = strings.ReplaceAll(s, "[!", "[^")
		if _, err := path.Match(s, ""); err != nil {
			return ignoreRule{}, false
		}
		r.segs = append(r.segs, s)
	}
	return r, true
}

// trimUnescapedSpaces drops trailing spaces unless a backslash quotes one.
func trimUnescapedSpaces(line string) string {
	for strings.HasSuffix(line, " ") && !strings.HasSuffix(line, `\ `) {
		line = line[:len(line)-1]
	}
	return line
}

// Match reports whether a pattern matches the repo-relative slash path
// rel, a directory when dir is set, and if so whether the last matching
// pattern ignores it or, negated, takes it back. A path outside base
// matches nothing.
func (g GitIgnore) Match(rel string, dir bool) (matched, ignored bool) {
	sub := rel
	if g.base != "." {
		var ok bool
		if sub, ok = strings.CutPrefix(rel, g.base+"/"); !ok {
			return false, false
		}
	}
	names := strings.Split(sub, "/")
	c := g.Cursor()
	for _, n := range names[:len(names)-1] {
		c = c.Step(n)
	}
	return c.Match(names[len(names)-1], dir)
}
