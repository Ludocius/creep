package report

import (
	"errors"
	"fmt"
)

// VendorSkipped totals the files listed without being read because they
// sit in a tree the repository ignores and git does not track: reason
// vendor, or vendor_exceeds_read when the index disagrees with the tree
// (ADR 0039). A handed-over archive sets its own .git/index and ignore
// files, so this states how much the vendor rule left unread (threat model
// R9). Bytes are the regular files' sizes; a link counts as a file of no
// bytes. New always sets it when a file is listed vendor; a v1 report
// written before ADR 0039 has none.
type VendorSkipped struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

var errVendorBytes = errors.New("vendor bytes")

// vendorSkipped counts the vendor files in files and pairs them with
// bytes, the walk's total; nil when no file is vendor.
func vendorSkipped(files []NotEvaluated, bytes int64) (*VendorSkipped, error) {
	n := 0
	for _, f := range files {
		if f.Reason == SkipVendor || f.Reason == SkipVendorExceedsRead {
			n++
		}
	}
	switch {
	case bytes < 0, n == 0 && bytes != 0:
		return nil, fmt.Errorf("%w: %w: %d bytes for %d vendor files", ErrInvalid, errVendorBytes, bytes, n)
	case n == 0:
		return nil, nil
	}
	return &VendorSkipped{Files: n, Bytes: bytes}, nil
}

// checkVendorSkipped checks a report read back: the totals must match its
// own not-evaluated list.
func checkVendorSkipped(c Coverage) error {
	if c.VendorSkipped == nil {
		return nil
	}
	want, err := vendorSkipped(c.NotEvaluated, c.VendorSkipped.Bytes)
	if err != nil {
		return err
	}
	if want == nil || want.Files != c.VendorSkipped.Files {
		return fmt.Errorf("%w: vendor_skipped counts %d files, not_evaluated lists another number", ErrInvalid, c.VendorSkipped.Files)
	}
	return nil
}

// Text is the line every human-readable format prints, such as "vendor:
// 3 files, 1200 bytes listed without being read (ignored, untracked
// trees)", or "" for none. It holds counts only, never a path.
func (v *VendorSkipped) Text() string {
	if v == nil {
		return ""
	}
	noun := "files"
	if v.Files == 1 {
		noun = "file"
	}
	return fmt.Sprintf("vendor: %d %s, %d bytes listed without being read (ignored, untracked trees)", v.Files, noun, v.Bytes)
}

// VendorTreesText is the line every human-readable format prints when the
// walk listed whole ignored, untracked directories once without walking
// them (reason vendor_tree, ADR 0043), such as "vendor trees: 2
// directories listed whole without being walked (...); their files and
// bytes are not counted", or "" for none. VendorSkipped counts files only,
// so this line keeps a tree from reading as zero bytes left unread. It
// holds counts only, never a path.
func VendorTreesText(files []NotEvaluated) string {
	n := 0
	for _, f := range files {
		if f.Reason == SkipVendorTree {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("vendor trees: %s listed whole without being walked (ignored, untracked, under a git index that agrees with the working tree); their files and bytes are not counted",
		plural(n, "directory", "directories"))
}
