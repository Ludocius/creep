package vendortree

import (
	"context"
	"path"
	"strings"

	"github.com/sneakercreepers/creep/internal/gitindex"
	"github.com/sneakercreepers/creep/internal/repofile"
)

const (
	// IndexPath is the index of the repository at the scan root.
	IndexPath = ".git/index"
	// ExcludePath holds the repository's own ignore patterns beside its
	// .gitignore files.
	ExcludePath = ".git/info/exclude"
	// MaxIgnoreBytes bounds one ignore file. A larger one is not read, so
	// it ignores nothing and its files are read (fail closed).
	MaxIgnoreBytes = 256 << 10
	// MaxIgnoreRules, MaxIgnoreSegments and MaxIgnorePatternBytes bound
	// the ignore patterns one walk loads, over every .gitignore and
	// info/exclude together (v0.6 architecture review and tester review):
	// the patterns, their names ("/"-separated parts, a run of "**" counting
	// once) and those names' bytes. A file's check matches it against the
	// patterns of each directory above it, and one pattern costs its names
	// times the path's depth + 1 name matches, each bounded by the two
	// names' bytes, so the caps bound one check at MaxIgnoreRules patterns
	// and MaxIgnoreSegments x (depth + 1) name matches over at most
	// MaxIgnorePatternBytes of pattern text. The worst cases measured are
	// about 1 ms per file at the caps with patterns built to be slow (cli
	// BenchmarkWalkMaxIgnore on an i7-10510U, 2,000 files: 1.9 s at the
	// pattern cap, 0.8 s for one pattern at the segment cap, 0.7 s for one
	// at the byte cap); the scan deadline still ends the walk. Real
	// ignore files hold tens to a few hundred short patterns. A repository
	// past any cap proves nothing (Overflowed), so every file is read (fail
	// safe).
	MaxIgnoreRules        = 2048
	MaxIgnoreSegments     = 8192
	MaxIgnorePatternBytes = 64 << 10
)

// Proofs answers whether a file belongs to a tree the repository ignores
// and git does not track, so it may be listed as vendor without being read
// (#366). Both must hold:
//
//   - the repository's own ignore patterns (repofile.GitIgnore: the
//     .gitignore of each directory above the file, nearest first, then
//     .git/info/exclude) ignore the file or a directory above it; as in
//     git, a file under an ignored directory is ignored whatever a deeper
//     pattern says;
//   - git tracks nothing in the topmost ignored directory, or the file
//     itself, and nothing above it that could hold it (a submodule): an
//     install or a build output is never committed, and anything committed
//     is the author's code (#213). The check compares file identity, not
//     names (trackedIndex), so a tracked name that the file system
//     resolves into the tree counts.
//
// No directory, file or tool name is believed: a tree the repository does
// not ignore is read, whatever it is called. With no git index creep can
// read whole, nothing is proven, so every file is read like first-party
// code. Patterns are read once per directory and answers kept per tree.
type Proofs struct {
	ctx          context.Context // the scan deadline (#260)
	tree         Tree
	tracked      *trackedIndex
	loaded       bool
	indexOK      bool
	trusted      bool // the index agrees with the working tree (indexMatchesTree), so vendor is not bounded
	off          bool // nothing is proven: a catch-all pattern, too many patterns or a fail-closed rewalk
	overflow     bool // the walk loaded more patterns than the caps allow
	loadedIgnore ignoreSize
	exclude      repofile.GitIgnore
	rules        map[string]repofile.GitIgnore // by directory, "." is the root
	dirs         map[string]bool               // directory: ignored by its own patterns
	trees        map[string]bool               // topmost ignored entry: proven
}

// catchAllProbe is a name no real ignore pattern targets: patterns at the
// root that ignore it (such as *, /* or **) ignore the whole repository,
// so they prove nothing (#376 auditor M2).
const catchAllProbe = "creep-catch-all-probe-7f3a"

// None proves nothing, so every file is read.
func None(ctx context.Context, tree Tree) *Proofs {
	p := New(ctx, tree)
	p.loaded, p.off = true, true
	return p
}

// New proves vendor trees of tree; ctx is the scan deadline.
func New(ctx context.Context, tree Tree) *Proofs {
	return &Proofs{
		ctx: ctx, tree: tree,
		rules: map[string]repofile.GitIgnore{}, dirs: map[string]bool{}, trees: map[string]bool{},
	}
}

// Trusted reports whether the git index agrees with the working tree
// (indexMatchesTree, #380); vendor proven behind any other index is
// bounded by the caller (Weight).
func (p *Proofs) Trusted() bool { return p.trusted }

// Overflowed reports whether the walk loaded more patterns than
// MaxIgnoreRules, MaxIgnoreSegments or MaxIgnorePatternBytes allow. Files answered before the cap was reached may have been proven,
// so the caller walks again with None.
func (p *Proofs) Overflowed() bool { return p.overflow }

// Proven reports whether rel is in an ignored, untracked tree. Past the
// scan deadline nothing is proven: reading the index and the ignore files
// and comparing a tree's identity read and stat the repository, which the
// deadline ends, so a file is then read or listed like first-party code
// (fail closed).
func (p *Proofs) Proven(rel string) bool {
	if p.ctx.Err() != nil {
		return false
	}
	p.load()
	if p.off || !p.indexOK || p.tracked.folded.touches(rel) {
		return false
	}
	tree, ok := p.ignoredTree(rel)
	if !ok || p.off {
		return false
	}
	found, done := p.trees[tree]
	if !done {
		found = p.installed(tree)
		p.trees[tree] = found
	}
	return found
}

func (p *Proofs) load() {
	if p.loaded {
		return
	}
	p.loaded = true
	p.tracked, p.indexOK, p.trusted = readTracked(p.ctx, p.tree)
	p.exclude = p.readIgnore(".", ExcludePath)
	if p.ignores(catchAllProbe, true) || p.ignores(catchAllProbe, false) {
		p.off = true
	}
}

// ignoredTree returns the topmost directory above rel that the patterns
// ignore, or rel itself when only a pattern for the file does.
func (p *Proofs) ignoredTree(rel string) (string, bool) {
	for i := 0; i < len(rel); i++ {
		if rel[i] != '/' {
			continue
		}
		dir := rel[:i]
		ignored, done := p.dirs[dir]
		if !done {
			ignored = p.ignores(dir, true)
			p.dirs[dir] = ignored
		}
		if ignored {
			return dir, true
		}
	}
	return rel, p.ignores(rel, false)
}

// ignores applies git's precedence to rel, whose directories above are not
// ignored: the nearest .gitignore with a matching pattern decides, then
// info/exclude.
func (p *Proofs) ignores(rel string, dir bool) bool {
	for d := parentDir(rel); ; d = parentDir(d) {
		if matched, ignored := p.rulesIn(d).Match(rel, dir); matched {
			return ignored
		}
		if d == "." {
			break
		}
	}
	matched, ignored := p.exclude.Match(rel, dir)
	return matched && ignored
}

// rulesIn returns the patterns of dir's .gitignore, read once.
func (p *Proofs) rulesIn(dir string) repofile.GitIgnore {
	g, done := p.rules[dir]
	if !done {
		g = p.readIgnore(dir, path.Join(dir, ".gitignore"))
		p.rules[dir] = g
	}
	return g
}

// readIgnore parses the ignore file at name for patterns under base; a
// missing, irregular or oversized file has none. Past any cap on the
// patterns in all, nothing more is read and nothing is proven.
func (p *Proofs) readIgnore(base, name string) repofile.GitIgnore {
	if p.overflow {
		return repofile.GitIgnore{}
	}
	data, err := p.tree.ReadFile(name, MaxIgnoreBytes)
	if err != nil {
		data = nil
	}
	g := repofile.ParseGitIgnore(base, data)
	if !p.loadedIgnore.add(g) {
		p.overflow, p.off = true, true
		return repofile.GitIgnore{}
	}
	return g
}

// installed reports whether git provably tracks nothing in tree. A tree
// whose path is not ASCII never is: a cheap guard beside the identity
// check, as git and the file system may spell such names in different
// Unicode forms (macOS).
func (p *Proofs) installed(tree string) bool {
	return isASCII(tree) && !p.tracked.tracks(p.tree, tree)
}

// readTracked reads the paths the repository's git index tracks; ok is
// false when there is no index or it cannot be read whole. trusted says
// the index agrees with the working tree (indexMatchesTree, #380): an
// index that does not still names tracked paths, which only keeps more
// files read, but the vendor it proves is bounded (Weight).
func readTracked(ctx context.Context, tree Tree) (tracked *trackedIndex, ok, trusted bool) {
	data, err := tree.ReadFile(IndexPath, gitindex.MaxBytes)
	if err != nil {
		return nil, false, false
	}
	entries, err := gitindex.Entries(data)
	if err != nil {
		return nil, false, false
	}
	paths := make([]string, len(entries))
	for i, e := range entries {
		paths[i] = e.Path
	}
	return newTrackedIndex(paths), true, indexMatchesTree(ctx, tree, entries)
}

func isASCII(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r >= 0x80 })
}

// ignoreSize is what a walk has loaded, against the caps.
type ignoreSize struct{ rules, segs, bytes int }

// add counts g and reports whether the walk is still within every cap.
func (n *ignoreSize) add(g repofile.GitIgnore) bool {
	segs, bytes := g.Size()
	n.rules += g.Rules()
	n.segs += segs
	n.bytes += bytes
	return n.rules <= MaxIgnoreRules && n.segs <= MaxIgnoreSegments && n.bytes <= MaxIgnorePatternBytes
}
