package reader

import "strings"

// maxHeldGuards caps the guards the walk holds until an assignment pairs
// their name with a tracked one (#581), nearest to the sink first.
const maxHeldGuards = 8

// heldGuard is a guard the walk met before any assignment gave one of its
// names a tracked partner. Its names are read once, when it is held, so
// each later assignment costs its own targets times maxHeldGuards, never
// the held lines' bytes again (#651 A2).
type heldGuard struct {
	line  int
	names map[string]bool
}

// heldGuards are the guards the walk holds, nearest to the sink first.
type heldGuards []heldGuard

// hold keeps guard line n unless maxHeldGuards are already held.
func (h heldGuards) hold(line string, n int) heldGuards {
	if len(h) >= maxHeldGuards {
		return h
	}
	return append(h, heldGuard{line: n, names: identifiers(line, map[string]bool{})})
}

// release adds to out each held guard, with its first body line, that
// tests a name in paired, and returns the guards still held. The walk
// meets such a guard before the assignment that gives it a tracked
// partner, as `if !ok {` after `v, ok := allowed[k]`: without it the slice
// skips the check that rejects the input (#581).
func (h heldGuards) release(lines []string, paired []string, sink int, out []int) (heldGuards, []int) {
	if len(paired) == 0 {
		return h, out
	}
	kept := h[:0]
	for _, g := range h {
		if !g.tests(paired) {
			kept = append(kept, g)
			continue
		}
		out = append(out, guardBody(lines, g.line, sink)...)
		out = append(out, g.line)
	}
	return kept, out
}

// drop forgets the held guards that test a target of an untracked
// assignment above them: they test that assignment's value, not the
// tracked one's, so a target list farther up must not pair them. Without
// it `_, ok = allowed["ls"]` between `cmd, ok := input, true` and
// `if !ok {` would show the guard as a check on cmd (#651 A1).
func (h heldGuards) drop(lhs string) heldGuards {
	if len(h) == 0 {
		return h
	}
	targets := bareTargets(lhs)
	kept := h[:0]
	for _, g := range h {
		if !g.tests(targets) {
			kept = append(kept, g)
		}
	}
	return kept
}

// tests reports whether the guard names any of names.
func (g heldGuard) tests(names []string) bool {
	for _, name := range names {
		if g.names[name] {
			return true
		}
	}
	return false
}

// pairedTargets returns the bare targets of a target list that are not
// tracked, when another bare target is: the names assigned together with
// a tracked one, as ok in Go's `v, ok := allowed[k]` or err in
// `v, err := parse(k)` (#581). A single target, or a list whose only
// tracked name is a receiver or field, pairs nothing.
func pairedTargets(lhs string, tracked map[string]bool) []string {
	if !strings.Contains(lhs, ",") {
		return nil
	}
	targets := bareTargets(lhs)
	var out []string
	for _, name := range targets {
		if !tracked[name] {
			out = append(out, name)
		}
	}
	if len(out) == len(targets) {
		return nil
	}
	return out
}

// nonTargets are names in a target list that are not targets: a
// receiver, declaration words, and the keyword of a guard or loop that
// assigns in its header, as Go's `if v, ok := m[k]; ok {`.
var nonTargets = map[string]bool{
	"self": true, "var": true, "const": true, "let": true,
	"if": true, "for": true, "while": true, "with": true, "async": true,
}

// bareTargets returns the names lhs assigns as plain variables: not a
// receiver or field (`self.a`, `obj.b`), not an index inside brackets
// (`d[k]`) and not one of nonTargets (#651 A3).
func bareTargets(lhs string) []string {
	var out []string
	depth := 0
	for i := 0; i < len(lhs); {
		c := lhs[i]
		switch c {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		}
		if !isNameStart(c) {
			i++
			continue
		}
		j := i + 1
		for j < len(lhs) && (isNameStart(lhs[j]) || lhs[j] >= '0' && lhs[j] <= '9') {
			j++
		}
		name := lhs[i:j]
		field := i > 0 && lhs[i-1] == '.' || j < len(lhs) && lhs[j] == '.'
		if depth == 0 && !field && !nonTargets[name] {
			out = append(out, name)
		}
		i = j
	}
	return out
}
