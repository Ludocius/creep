package vendortree

import (
	"context"
	"io/fs"
	"path"

	"github.com/sneakercreepers/creep/internal/discover"
	"github.com/sneakercreepers/creep/internal/redact"
)

// Weight weighs a walk: the bytes of the files listed vendor that
// discovery would open (discover.MaybeSource), and the files it is given,
// to be weighed only if the bound applies. A vendor file whose size cannot
// be read (unsized) weighs more than any read. .gitignore files count on
// neither side. It also totals the bytes of every file listed vendor,
// whatever its name, for the report (threat model R9).
type Weight struct {
	vendor      int64
	unsized     bool
	given       []sizedFile
	vendorBytes int64
}

type sizedFile struct {
	rel  string
	size int64
}

// Add weighs the walked regular file rel: vendor or given to discovery.
func (w *Weight) Add(rel string, d fs.DirEntry, vendor bool) {
	code := discover.MaybeSource(rel) && path.Base(rel) != ".gitignore"
	if !vendor && !code {
		return
	}
	info, err := d.Info()
	if vendor && err == nil {
		w.vendorBytes += info.Size()
	}
	switch {
	case !code:
	case vendor && err != nil:
		w.unsized = true
	case vendor:
		w.vendor += info.Size()
	case err == nil:
		w.given = append(w.given, sizedFile{rel, info.Size()})
	}
}

// VendorBytes is the bytes of the regular files listed vendor; a file
// whose size cannot be read counts none.
func (w Weight) VendorBytes() int64 { return w.vendorBytes }

// Exceeded is the vendor bound (#380): vendor hides more code bytes than
// discovery reads. Only a given file discovery reads whole as text counts
// as read (discover.ReadsAsText, at most redact.MaxFileBytes), so a large
// binary or data file cannot pad the read side. Its head is read only
// until the read bytes reach the vendor bytes. Past the scan deadline, or
// when a head cannot be read, the file does not count (fail closed).
func (w Weight) Exceeded(ctx context.Context, tree Tree) bool {
	if w.unsized {
		return true
	}
	var read int64
	for _, f := range w.given {
		if read >= w.vendor {
			return false
		}
		if ctx.Err() != nil {
			return true
		}
		if f.size <= redact.MaxFileBytes && readsAsText(tree, f.rel) {
			read += f.size
		}
	}
	return w.vendor > read
}

func readsAsText(tree Tree, rel string) bool {
	head, err := tree.ReadHead(rel, discover.HeadBytes)
	return err == nil && discover.ReadsAsText(rel, head)
}
