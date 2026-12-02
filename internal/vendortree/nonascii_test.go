package vendortree

import (
	"strings"
	"testing"
)

// TestNonASCIINamesNeverReachMatching (v0.7 review A3) pins the guard the
// #388 cost bound rests on: repofile matches a name that is not ASCII
// through path.Match, at many times the bound for 255-byte names at the
// wildcard cap, so ignoredTree and topIgnored must answer such a name as its
// own tree without matching it, and no cursor may be stepped with it. The
// ASCII twin of the name, which no pattern matches, shows the answer comes
// from the guard, not from a pattern.
func TestNonASCIINamesNeverReachMatching(t *testing.T) {
	repo := installRepo(t, fill("", starChunk, MaxIgnoreWildcardUnits)[0])
	p := openProofs(t, repo)
	p.Proven("app.py")
	if got := p.CapExceeded(); got != "" {
		t.Fatalf("the patterns pass the %q cap; the test needs them at, not past, the wildcard cap", got)
	}
	ascii := "e" + strings.Repeat("a", 254)
	if _, ok := p.ignoredTree(ascii); ok {
		t.Fatalf("a pattern matches %q; the test needs patterns that match neither name", ascii)
	}
	name := "é" + strings.Repeat("a", 253)
	tests := []struct{ rel, want string }{
		{name, name},
		{name + "/x.c", name},
		{"src/" + name, "src/" + name},
		{"src/" + name + "/deep/x.c", "src/" + name},
	}
	for _, tt := range tests {
		if tree, ok := p.ignoredTree(tt.rel); !ok || tree != tt.want {
			t.Errorf("ignoredTree(%q) = %q, %v; want %q as its own tree, unmatched", tt.rel, tree, ok, tt.want)
		}
		if p.Proven(tt.rel) {
			t.Errorf("Proven(%q): a tree that is not ASCII is never vendor", tt.rel)
		}
	}
	for _, f := range p.stack {
		if !isASCII(f.dir) {
			t.Errorf("a cursor was stepped into %q", f.dir)
		}
	}
	if len(p.stack) > 2 {
		t.Errorf("the stack holds %d frames; only the root and src may be stepped", len(p.stack))
	}
}
