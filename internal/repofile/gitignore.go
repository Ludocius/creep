package repofile

import "strings"

// GitIgnore holds the patterns of one .gitignore or info/exclude file, in
// git's gitignore syntax: "#" comments, "!" negation, a trailing "/" for
// directories only, a "/" at the start or in the middle anchoring the
// pattern to the file's directory, "*", "?", "[...]" within a name and
// "**" across directories. It names no tool, language or directory: the
// repository's own patterns decide (#366).
type GitIgnore struct {
	base        string // repo-relative directory the patterns apply under; "." is the root
	rules       []ignoreRule
	set         *globSet // every wildcard name the rules match against a path name
	unsupported int      // patterns creep cannot match exactly as git does (gitGlob)
}

type ignoreRule struct {
	segs     []string // pattern names, "/"-separated; a run of "**" is one
	ids      []int    // each name's id in the GitIgnore's globSet, -1 when it is compared whole or walked ("**")
	negate   bool
	dirOnly  bool
	anchored bool // matched from base; otherwise against the last name only
}

// utf8BOM is the UTF-8 byte order mark, written as escapes since Go
// refuses it inside a source file.
const utf8BOM = "\xef\xbb\xbf"

// ParseGitIgnore parses data, the patterns of a file in the repo-relative
// directory base. A pattern creep cannot match exactly as git does (a
// class path.Match refuses or reads otherwise, a trailing backslash)
// matches nothing and is counted in IgnoreSize.Unsupported, so the caller
// can prove nothing rather than lose a git negation. A leading UTF-8 byte
// order mark is skipped, as git skips it (v0.6 release pentest).
func ParseGitIgnore(base string, data []byte) GitIgnore {
	g := GitIgnore{base: base, set: &globSet{}}
	for _, line := range strings.Split(strings.TrimPrefix(string(data), utf8BOM), "\n") {
		r, ok, unsupported := parseIgnoreLine(strings.TrimSuffix(line, "\r"))
		if unsupported {
			g.unsupported++
		}
		if ok {
			r.ids = g.setIDs(r)
			g.rules = append(g.rules, r)
		}
	}
	return g
}

// setIDs puts r's wildcard names in g's set and returns each name's id.
// An anchored "**" is walked, never matched against a name; an
// unanchored one is a name pattern ("**" is "*" to path.Match).
func (g GitIgnore) setIDs(r ignoreRule) []int {
	ids := make([]int, len(r.segs))
	for i, name := range r.segs {
		ids[i] = -1
		if strings.ContainsAny(name, "*?[") && (name != "**" || !r.anchored) {
			ids[i] = g.set.add(name)
		}
	}
	return ids
}

// IgnoreSize is what matching against a GitIgnore can cost. One match of
// a path costs at most Names x (the path's depth + 1) name matches. A
// literal name stops at its first differing byte. The wildcard names
// (holding *, ? or [) of one GitIgnore read an ASCII path name together,
// once, WildcardUnits/64 words per byte (globSet, #388), whatever the rule
// count; any other path name goes through path.Match, which rescans each
// at every position. A caller bounds the cost by every field, not by
// Rules alone.
type IgnoreSize struct {
	Rules         int // patterns
	Names         int // pattern names, a run of "**" counting once
	Bytes         int // bytes of every pattern name
	WildcardUnits int // states of the wildcard automaton: a byte plus one per wildcard name, per file rounded up to 64
	LongestName   int // bytes of the longest pattern name
	Unsupported   int // patterns creep cannot match exactly as git does, matched as nothing
}

// Add sums o into s, keeping the longest name.
func (s *IgnoreSize) Add(o IgnoreSize) {
	s.Rules += o.Rules
	s.Names += o.Names
	s.Bytes += o.Bytes
	s.WildcardUnits += o.WildcardUnits
	s.LongestName = max(s.LongestName, o.LongestName)
	s.Unsupported += o.Unsupported
}

// Empty reports whether g holds no pattern.
func (g GitIgnore) Empty() bool { return len(g.rules) == 0 }

// Size is what matching against g can cost (IgnoreSize).
func (g GitIgnore) Size() IgnoreSize {
	s := IgnoreSize{Rules: len(g.rules), Unsupported: g.unsupported}
	if g.set != nil {
		s.WildcardUnits = g.set.units()
	}
	for _, r := range g.rules {
		s.Names += len(r.segs)
		for _, name := range r.segs {
			s.Bytes += len(name)
			s.LongestName = max(s.LongestName, len(name))
		}
	}
	return s
}

// parseIgnoreLine parses one line; unsupported says it holds a pattern
// creep cannot match exactly as git does.
func parseIgnoreLine(line string) (r ignoreRule, ok, unsupported bool) {
	line = trimUnescapedSpaces(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return ignoreRule{}, false, false
	}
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
		return ignoreRule{}, false, false
	}
	for _, s := range strings.Split(line, "/") {
		if s == "**" && len(r.segs) > 0 && r.segs[len(r.segs)-1] == "**" {
			continue
		}
		glob, exact := gitGlob(s)
		if !exact {
			return ignoreRule{}, false, true
		}
		r.segs = append(r.segs, glob)
	}
	return r, true, false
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
