package repofile

import (
	"path"
	"slices"
)

// IgnoreCursor is where a GitIgnore's patterns stand at one directory at
// or under the file's base: for each anchored pattern still alive, the
// positions in its names that the directory's path can have reached. A
// walk steps a cursor once per directory and asks it about the entries
// there, so matching an entry costs one name match per live position and
// per unanchored pattern, never the path's depth again (v0.6 auditor
// review: a deep chain of directories made the whole-path match cost
// grow with every level).
type IgnoreCursor struct {
	rules []ignoreRule
	set   *globSet
	live  []liveRule // anchored rules with a reachable position, by rule index
}

type liveRule struct {
	rule int
	pos  []int // sorted positions in rules[rule].segs; len(segs) is the end
}

// Cursor is g's cursor at its own directory, before any name.
func (g GitIgnore) Cursor() IgnoreCursor {
	c := IgnoreCursor{rules: g.rules, set: g.set}
	for i, r := range g.rules {
		if r.anchored {
			c.live = append(c.live, liveRule{rule: i, pos: r.closure([]int{0})})
		}
	}
	return c
}

// Step is the cursor at the child directory name.
func (c IgnoreCursor) Step(name string) IgnoreCursor {
	next := IgnoreCursor{rules: c.rules, set: c.set}
	m := &nameMatch{name: name, set: c.set}
	for _, l := range c.live {
		if pos := c.rules[l.rule].advance(l.pos, m); len(pos) > 0 {
			next.live = append(next.live, liveRule{rule: l.rule, pos: pos})
		}
	}
	return next
}

// Match reports whether a pattern matches the entry name in the cursor's
// directory, a directory when dir is set, and if so whether the last
// matching pattern ignores it or, negated, takes it back.
func (c IgnoreCursor) Match(name string, dir bool) (matched, ignored bool) {
	m := &nameMatch{name: name, set: c.set}
	j := len(c.live) - 1
	for i := len(c.rules) - 1; i >= 0; i-- {
		for j >= 0 && c.live[j].rule > i {
			j--
		}
		r := c.rules[i]
		if r.dirOnly && !dir {
			continue
		}
		var hit bool
		switch {
		case !r.anchored:
			hit = m.seg(r, 0)
		case j >= 0 && c.live[j].rule == i:
			hit = r.accepts(c.live[j].pos, m)
		}
		if hit {
			return true, !r.negate
		}
	}
	return false, false
}

// advance is the positions reached from pos by one more path name. A "**"
// in the middle or at the start matches zero or more names; a trailing
// one matches one or more (everything inside).
func (r ignoreRule) advance(pos []int, m *nameMatch) []int {
	last := len(r.segs) - 1
	var next []int
	for _, i := range pos {
		switch {
		case i > last:
		case r.segs[i] == "**" && i == last:
			next = append(next, i, i+1)
		case r.segs[i] == "**":
			next = append(next, i)
		default:
			if m.seg(r, i) {
				next = append(next, i+1)
			}
		}
	}
	slices.Sort(next)
	return r.closure(slices.Compact(next))
}

// accepts reports whether one more name, the entry's, ends the pattern.
func (r ignoreRule) accepts(pos []int, m *nameMatch) bool {
	last := len(r.segs) - 1
	for _, i := range pos {
		switch {
		case i != last:
		case r.segs[i] == "**":
			return true
		default:
			if m.seg(r, i) {
				return true
			}
		}
	}
	return false
}

// closure adds, for each position at a "**" before the last name, the
// position after it: the "**" may match no name. pos is sorted and stays
// so; a run of "**" is one name, so one step is enough.
func (r ignoreRule) closure(pos []int) []int {
	last := len(r.segs) - 1
	out := pos
	for _, i := range pos {
		if i < last && r.segs[i] == "**" {
			out = append(out, i+1)
		}
	}
	if len(out) == len(pos) {
		return pos
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// nameMatch is one path name being matched against a cursor's rules. The
// GitIgnore's wildcard names are run over it together, once, on the
// first one a rule asks about.
type nameMatch struct {
	name string
	set  *globSet
	ran  bool
	hits []uint64 // the set's final states; nil for a name path.Match reads
}

// seg reports whether name i of r matches the path name, as path.Match
// does.
func (m *nameMatch) seg(r ignoreRule, i int) bool {
	id := r.ids[i]
	if id < 0 {
		return r.segs[i] == m.name
	}
	if !m.ran {
		m.hits, m.ran = m.set.matches(m.name), true
	}
	if m.hits == nil {
		ok, _ := path.Match(r.segs[i], m.name)
		return ok
	}
	return m.set.hit(m.hits, id)
}
