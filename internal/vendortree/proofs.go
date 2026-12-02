package vendortree

import (
	"context"
	"errors"
	"io/fs"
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
	// nothing is proven (CapIgnoreUnreadable): read as empty it could drop
	// a git negation (v0.6 release pentest).
	MaxIgnoreBytes = 256 << 10
	// The Max* caps below bound the ignore patterns one walk loads, over
	// every .gitignore and info/exclude together (v0.6 architecture,
	// tester and auditor reviews), by what matching costs
	// (repofile.IgnoreSize). Ignore is decided per directory, as in git:
	// each directory is matched once against the cursors its parent
	// stepped (repofile.IgnoreCursor), an ignored one decides everything
	// under it, and an entry costs one name match per live pattern
	// position and per unanchored pattern, whatever its depth (v0.6
	// auditor review). A literal name stops at its first differing byte;
	// the wildcard names of one ignore file read the entry name together,
	// once, as one Shift-And automaton (repofile.IgnoreSize.WildcardUnits,
	// #388), whatever the rule count or a class holds; a name that is not
	// ASCII is never matched (ignoredTree). One entry is thus bounded by
	// MaxIgnoreRules patterns, MaxIgnoreSegments live positions,
	// MaxIgnorePatternBytes of names compared byte by byte and
	// MaxIgnoreWildcardUnits/64 words per byte of the name over every
	// file (a file pays at least one word), no name longer than
	// MaxIgnoreNameBytes. Measured with patterns built to be slow (cli
	// BenchmarkWalkMaxIgnore, BenchmarkWalkLongNames and
	// BenchmarkWalkDeepChain; BenchmarkMatchLongNames without the walk; an
	// i7-10510U), per entry: 0.08 ms at the pattern cap, 0.03 ms at the
	// segment and byte caps, none measurable down a chain 1,000
	// directories deep, and at most 0.6 ms (1 ms on a loaded machine) for
	// 255-byte names at the wildcard cap: 0.01 ms of bracket classes,
	// 0.1 ms of star chunks or 2,047 rules of "*z", 0.15 ms of 128 files
	// of "*z", 0.2 to 0.56 ms of 64 files of two-word names, 0.58 ms of a
	// chain of 128 nested files of one anchored wildcard each (12 to 21 ms
	// before #388). The scan deadline still ends the walk. Real ignore
	// files hold tens to a few hundred short patterns; GitHub's
	// VisualStudio template is 1,792 units, so 8 Ki units fit it beside
	// dozens of per-package files, but past about 128 ignore files that
	// hold any wildcard (a word each) nothing is proven. A repository
	// past any cap proves nothing (CapExceeded), so every file is read
	// (fail safe) and every report names the cap.
	MaxIgnoreRules         = 2048
	MaxIgnoreSegments      = 8192
	MaxIgnorePatternBytes  = 64 << 10
	MaxIgnoreWildcardUnits = 8 << 10
	MaxIgnoreNameBytes     = 256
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
	trusted      bool   // the index agrees with the working tree (indexMatchesTree), so vendor is not bounded
	off          bool   // nothing is proven: a catch-all pattern, a cap exceeded or a fail-closed rewalk
	exceeded     string // the cap on ignore patterns the walk went past, "" for none
	loadedIgnore repofile.IgnoreSize
	exclude      repofile.GitIgnore
	rules        map[string]repofile.GitIgnore // by directory, "." is the root
	stack        []frame                       // the directories of the last answer, the root first
	dirs         map[string]string             // directory: the topmost ignored directory at or above it, "" for none
	trees        map[string]bool               // topmost ignored entry: proven
}

// frame is the ignore state at one directory no pattern ignores: a cursor
// for each .gitignore with patterns at or above it, the nearest last, and
// one for info/exclude. A child's frame steps each cursor by one name, so
// a directory is matched once, whatever its depth (v0.6 auditor review).
type frame struct {
	dir     string
	cursors []repofile.IgnoreCursor
	exclude repofile.IgnoreCursor
}

// catchAllProbe is a name no real ignore pattern targets: patterns at the
// root that ignore it (such as *, /* or **) ignore the whole repository,
// so they prove nothing (#376 auditor M2).
const catchAllProbe = "creep-catch-all-probe-7f3a"

// The caps on ignore patterns a walk can go past, as CapExceeded names
// them.
const (
	CapIgnoreRules         = "ignore_rules"
	CapIgnoreNames         = "ignore_names"
	CapIgnoreBytes         = "ignore_bytes"
	CapIgnoreWildcardBytes = "ignore_wildcard_bytes"
	CapIgnoreNameBytes     = "ignore_name_bytes"
	// CapIgnoreUnsupported: a pattern creep cannot match exactly as git
	// does (repofile.IgnoreSize.Unsupported). Matching it as nothing could
	// lose a git negation and prove vendor git does not ignore, so nothing
	// is proven (v0.6 tester review).
	CapIgnoreUnsupported = "ignore_unsupported_pattern"
	// CapIgnoreUnreadable: an ignore file that exists but cannot be read
	// whole without following a link (over MaxIgnoreBytes, a link, a
	// junction, not a regular file or unreadable). Its patterns are
	// unknown, and git reads a large file whole and refuses a linked
	// .gitignore, so nothing is proven (v0.6 release pentest).
	CapIgnoreUnreadable = "ignore_file_unreadable"
)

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
		rules: map[string]repofile.GitIgnore{}, dirs: map[string]string{}, trees: map[string]bool{},
	}
}

// Trusted reports whether the git index agrees with the working tree
// (indexMatchesTree, #380); vendor proven behind any other index is
// bounded by the caller (Weight).
func (p *Proofs) Trusted() bool { return p.trusted }

// CapExceeded names the cap the walk's ignore patterns went past
// (MaxIgnoreRules, MaxIgnoreSegments, MaxIgnorePatternBytes,
// MaxIgnoreWildcardUnits or MaxIgnoreNameBytes, as CapIgnoreRules and the
// others), an unsupported pattern or an ignore file it could not read
// (CapIgnoreUnreadable), or "" for none. Files answered before it may have been proven,
// so the caller walks again with None and tells the operator why.
func (p *Proofs) CapExceeded() string { return p.exceeded }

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
	if !p.indexOK {
		// Nothing is proven without an index, so no ignore file is read
		// (a .git file of a worktree is not a cap passed).
		return
	}
	p.exclude = p.readIgnore(".", ExcludePath)
	root := frame{dir: ".", exclude: p.exclude.Cursor()}
	if g := p.rulesIn("."); !g.Empty() {
		root.cursors = []repofile.IgnoreCursor{g.Cursor()}
	}
	p.stack = []frame{root}
	if p.ignores(catchAllProbe, true) || p.ignores(catchAllProbe, false) {
		p.off = true
	}
}

// ignoredTree returns the topmost directory above rel that the patterns
// ignore, or rel itself when only a pattern for the file does. As in git,
// nothing under an ignored directory is matched again. A name that is not
// ASCII is not matched: any tree at or under it is not ASCII, which
// installed never proves, so it stands as its own tree and the answer is
// the one matching gave, without path.Match's rune reading on long names
// (#388).
func (p *Proofs) ignoredTree(rel string) (string, bool) {
	if top := p.topIgnored(parentDir(rel)); top != "" {
		return top, true
	}
	if !isASCII(path.Base(rel)) {
		return rel, true
	}
	return rel, p.ignores(rel, false)
}

// topIgnored is the topmost ignored directory at or above dir, "" for
// none; each directory is decided once.
func (p *Proofs) topIgnored(dir string) string {
	if dir == "." {
		return ""
	}
	if top, done := p.dirs[dir]; done {
		return top
	}
	top := p.topIgnored(parentDir(dir))
	if top == "" && (!isASCII(path.Base(dir)) || p.ignores(dir, true)) {
		top = dir
	}
	p.dirs[dir] = top
	return top
}

// ignores applies git's precedence to rel, whose directories above are not
// ignored: the nearest .gitignore with a matching pattern decides, then
// info/exclude.
func (p *Proofs) ignores(rel string, dir bool) bool {
	f := p.frameAt(parentDir(rel))
	name := path.Base(rel)
	for i := len(f.cursors) - 1; i >= 0; i-- {
		if matched, ignored := f.cursors[i].Match(name, dir); matched {
			return ignored
		}
	}
	matched, ignored := f.exclude.Match(name, dir)
	return matched && ignored
}

// frameAt returns the frame of dir, which no pattern ignores, from the
// stack of the last answer: the walk goes depth first, so each directory
// is stepped into once, and a later answer elsewhere (a link) steps again
// from the nearest directory they share.
func (p *Proofs) frameAt(dir string) frame {
	for len(p.stack) > 1 && !under(dir, p.stack[len(p.stack)-1].dir) {
		p.stack = p.stack[:len(p.stack)-1]
	}
	top := p.stack[len(p.stack)-1]
	for top.dir != dir {
		rest := strings.TrimPrefix(dir, top.dir+"/")
		if top.dir == "." {
			rest = dir
		}
		name, _, _ := strings.Cut(rest, "/")
		top = p.child(top, name)
		p.stack = append(p.stack, top)
	}
	return top
}

// child is the frame of the directory name in parent.
func (p *Proofs) child(parent frame, name string) frame {
	dir := name
	if parent.dir != "." {
		dir = parent.dir + "/" + name
	}
	f := frame{dir: dir, exclude: parent.exclude.Step(name), cursors: make([]repofile.IgnoreCursor, 0, len(parent.cursors)+1)}
	for _, c := range parent.cursors {
		f.cursors = append(f.cursors, c.Step(name))
	}
	if g := p.rulesIn(dir); !g.Empty() {
		f.cursors = append(f.cursors, g.Cursor())
	}
	return f
}

// under reports whether dir is d or lies below it.
func under(dir, d string) bool {
	return d == "." || dir == d || strings.HasPrefix(dir, d+"/")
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
// missing file has none. One that exists but cannot be read whole without
// following a link, or patterns past any cap in all, prove nothing, and
// nothing more is read.
func (p *Proofs) readIgnore(base, name string) repofile.GitIgnore {
	if p.exceeded != "" {
		return repofile.GitIgnore{}
	}
	data, err := p.tree.ReadFileNoFollow(name, MaxIgnoreBytes)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.stop(CapIgnoreUnreadable)
		return repofile.GitIgnore{}
	}
	g := repofile.ParseGitIgnore(base, data)
	p.loadedIgnore.Add(g.Size())
	if capped := exceededCap(p.loadedIgnore); capped != "" {
		p.stop(capped)
		return repofile.GitIgnore{}
	}
	return g
}

// stop proves nothing more and names why.
func (p *Proofs) stop(capped string) {
	p.exceeded, p.off = capped, true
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

// exceededCap names the first cap n goes past, "" for none.
func exceededCap(n repofile.IgnoreSize) string {
	switch {
	case n.Rules > MaxIgnoreRules:
		return CapIgnoreRules
	case n.Names > MaxIgnoreSegments:
		return CapIgnoreNames
	case n.Bytes > MaxIgnorePatternBytes:
		return CapIgnoreBytes
	case n.WildcardUnits > MaxIgnoreWildcardUnits:
		return CapIgnoreWildcardBytes
	case n.LongestName > MaxIgnoreNameBytes:
		return CapIgnoreNameBytes
	case n.Unsupported > 0:
		return CapIgnoreUnsupported
	}
	return ""
}
