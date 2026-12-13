package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"

	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/report"
	"github.com/Ludocius/creep/internal/vendortree"
)

// skipDirs are the top-level entries never walked or listed, whatever
// their type: version control and creep's own state. A link or junction
// there, or a worktree's .git file (it holds a local absolute path), is
// skipped like the directory. Only at the root: a nested ".git" or
// ".creep" is walked, so a repository cannot hide code by naming a folder
// after them.
var skipDirs = map[string]bool{".git": true, stateDir: true}

// repoFiles is what the walk found: the files discovery is given, in
// lexical order, and the files it lists without handing them over.
type repoFiles struct {
	paths       []string // repo-relative, slash-separated, lexical
	gaps        []report.NotEvaluated
	vendorBytes int64  // of the regular files listed vendor (report.VendorSkipped)
	vendorCap   string // the ignore-pattern cap that left no vendor proven (vendortree.Proofs.CapExceeded)
}

// sources is how many of the files could be source: at most this many go
// to the model whole (the scan-start notice, ADR 0017 D1).
func (f repoFiles) sources() int {
	n := 0
	for _, p := range f.paths {
		if discover.MaybeSource(p) {
			n++
		}
	}
	return n
}

// walkRepo lists every file under root in lexical order, so the same tree
// gives the same requests. Every regular file goes to discovery, which
// decides from the name and bytes what it reads (ADR 0017, #366), except a
// file listed by entryGap or, once the walk is over, by linkGap. A directory
// it may not read is listed (unreadable); any other walk error stops it.
// Past a deadline on ctx no vendor tree is proven (vendortree.Proofs) and no
// link is read, so the files go to discovery, which lists them unread, and
// the links are listed.
//
// Vendor that leaves discovery no file it opens is not believed: an
// archive can carry its own .git/index and an ignore file that would list
// the whole repository vendor (#376 auditor M2), so the walk runs again
// with no vendor proven and every file is read like first-party code, as
// it does when the ignore patterns go past any of vendortree's caps
// (MaxIgnoreRules, MaxIgnoreSegments, MaxIgnorePatternBytes,
// MaxIgnoreWildcardUnits, MaxIgnoreNameBytes): then vendorCap names the
// cap, which every report states, so the operator knows why installs
// were read. When the index disagrees with the working tree (a planted
// one), vendor that hides more code bytes than discovery reads stays
// unread but is listed vendor_exceeds_read, so the run is incomplete (boundVendor,
// #380): one decoy file cannot make a planted index pass. An index that
// agrees with the tree, as git writes it, is not bounded.
func walkRepo(ctx context.Context, root *os.Root) (repoFiles, error) {
	return walkRepoWith(ctx, root, walkOptions{})
}

// walkOptions change how walkRepoWith walks; the zero value is walkRepo.
type walkOptions struct {
	// treeOnce lists each ignored, untracked tree (vendortree.Proofs.ProvenDir)
	// as one vendor_tree entry, its directory, instead of walking it, when
	// the index agrees with the working tree (#472, #476, ADR 0043), so the
	// walk's time is bounded by what is outside installs. Its files and
	// bytes are then not counted: every report says so (report.VendorTreesText).
	// Under any other index every file is walked, as the vendor bound
	// weighs them, and listed vendor with its bytes (ADR 0039).
	treeOnce bool
	progress *walkProgress // nil prints nothing
}

// walkRepoWith is walkRepo with opts.
func walkRepoWith(ctx context.Context, root *os.Root, opts walkOptions) (repoFiles, error) {
	proofs := vendortree.New(ctx, scanTree{root})
	files, weight, err := walkOnce(ctx, root, proofs, opts)
	if err != nil {
		return repoFiles{}, err
	}
	if capped := proofs.CapExceeded(); capped != "" || !readsCode(files.paths) && hasVendor(files.gaps) {
		opts.progress.restart()
		reread, err := withoutWeight(walkOnce(ctx, root, vendortree.None(ctx, scanTree{root}), opts))
		reread.vendorCap = capped
		return reread, err
	}
	files.vendorBytes = weight.VendorBytes()
	if proofs.Trusted() {
		return files, nil
	}
	return boundVendor(ctx, root, files, weight), nil
}

// withoutWeight drops the weight of a walk that proves no vendor.
func withoutWeight(files repoFiles, _ vendortree.Weight, err error) (repoFiles, error) {
	return files, err
}

// readsCode reports whether discovery opens any of paths other than an
// ignore file, which only decides what else is vendor.
func readsCode(paths []string) bool {
	for _, p := range paths {
		if discover.MaybeSource(p) && path.Base(p) != ".gitignore" {
			return true
		}
	}
	return false
}

func walkOnce(ctx context.Context, root *os.Root, proofs *vendortree.Proofs, opts walkOptions) (repoFiles, vendortree.Weight, error) {
	w := repoWalk{proofs: proofs, tree: newWalkedTree(), opts: opts}
	if err := fs.WalkDir(root.FS(), ".", w.visit); err != nil {
		return repoFiles{}, vendortree.Weight{}, fmt.Errorf("walk repository: %w", err)
	}
	resolveLinks(ctx, root, &w.files, w.links, w.tree, w.proofs)
	return w.files, w.weight, nil
}

// hasVendor reports whether any gap is vendor or a whole vendor tree, so
// vendor that leaves discovery nothing to open is never believed, listed
// either way.
func hasVendor(gaps []report.NotEvaluated) bool {
	for _, g := range gaps {
		if g.Reason == report.SkipVendor || g.Reason == report.SkipVendorTree {
			return true
		}
	}
	return false
}

// repoWalk is the state of one walkRepo.
type repoWalk struct {
	proofs *vendortree.Proofs
	tree   *walkedTree
	files  repoFiles
	links  []pendingLink // gaps decided after the walk, in files.gaps order
	weight vendortree.Weight
	opts   walkOptions
}

func (w *repoWalk) visit(rel string, d fs.DirEntry, err error) error {
	if err != nil {
		return w.unreadable(rel, d, err)
	}
	if skipDirs[rel] && d.IsDir() {
		return fs.SkipDir
	}
	if skipDirs[rel] {
		return nil
	}
	w.opts.progress.entry(rel, d.IsDir())
	if d.IsDir() && w.listTreeOnce(rel) {
		// Recorded as reached, so a link to the tree itself is covered as
		// when it is walked; a link into it reaches nothing and is listed.
		w.tree.add(rel, true)
		w.files.gaps = append(w.files.gaps, report.NotEvaluated{Path: rel, Reason: report.SkipVendorTree})
		return fs.SkipDir
	}
	if !d.IsDir() && !d.Type().IsRegular() {
		w.links = append(w.links, pendingLink{gap: len(w.files.gaps), rel: rel, mode: d.Type()})
		w.files.gaps = append(w.files.gaps, report.NotEvaluated{Path: rel})
		return nil
	}
	w.tree.add(rel, d.IsDir())
	if d.IsDir() {
		return nil
	}
	if reason, send := entryGap(rel, w.proofs); !send {
		w.files.gaps = append(w.files.gaps, report.NotEvaluated{Path: rel, Reason: reason})
		if reason == report.SkipVendor {
			w.weight.Add(rel, d, true)
		}
		return nil
	}
	w.weight.Add(rel, d, false)
	w.files.paths = append(w.files.paths, rel)
	if discover.MaybeSource(rel) {
		w.tree.markRead(rel)
	}
	return nil
}

// listTreeOnce reports whether the directory rel is an ignored, untracked
// tree listed as one entry (walkOptions.treeOnce). Proofs.ProvenDir loads
// the index first, so Trusted is known when it is asked. A name report.New
// would refuse is walked, so its files keep their own reasons.
func (w *repoWalk) listTreeOnce(rel string) bool {
	return w.opts.treeOnce && report.ValidPath(rel) && w.proofs.ProvenDir(rel) && w.proofs.Trusted()
}

// unreadable lists a directory the walk may not read (an operating
// system permission, #463) as read_failed and skips it, so one such
// directory no longer stops the run, and the run is incomplete (exit 4,
// ADR 0007) and names it: a planted unreadable directory cannot hide code
// unreported. Any other error, or the root itself, stops the walk.
func (w *repoWalk) unreadable(rel string, d fs.DirEntry, err error) error {
	if rel == "." || d == nil || !d.IsDir() || !errors.Is(err, fs.ErrPermission) {
		return err
	}
	w.files.gaps = append(w.files.gaps, report.NotEvaluated{Path: rel, Reason: report.SkipReadFailed})
	return fs.SkipDir
}

// unreadableCount is how many gaps are read_failed: directories the walk
// could not read (unreadable) and files discovery could not read.
func unreadableCount(gaps []report.NotEvaluated) int {
	n := 0
	for _, g := range gaps {
		if g.Reason == report.SkipReadFailed {
			n++
		}
	}
	return n
}

// noteNotRepository tells the operator when the walked directory has no
// .git: creep walks everything under the current directory, so run from a
// home directory it reads far more than one repository (#463).
func noteNotRepository(w io.Writer, cmd string, root *os.Root) {
	if _, err := root.Lstat(".git"); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	fmt.Fprintf(w, "%s: no .git in the current directory; creep expects to run from a repository root and walks everything under it\n", cmd)
}

// entryGap says whether a regular file goes to discovery or, when it does
// not, why it is listed; every file is one or the other (#366):
//
//   - a name report.New would refuse on a finding (such as a\b.py on Unix
//     or a:b.py) is invalid_path, never dropped and never fatal, or
//     not_code when its name is a text format discovery never opens;
//   - a file of an ignored, untracked tree (vendortree.Proofs: the repository's
//     ignore patterns cover it and git tracks nothing in the tree) is
//     vendor, by design, without being read.
//
// Links and special files are listed by linkGap: creep never reads
// through them.
func entryGap(rel string, proofs *vendortree.Proofs) (report.SkipReason, bool) {
	switch {
	case !report.ValidPath(rel) && discover.MaybeSource(rel):
		return report.SkipInvalidPath, false
	case !report.ValidPath(rel):
		return report.SkipNotCode, false
	case proofs.Proven(rel):
		return report.SkipVendor, false
	}
	return "", true
}
