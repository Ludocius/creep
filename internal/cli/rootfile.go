package cli

import (
	"errors"
	"io"
	"os"
)

// errFileTooLarge means a file is over the reader's limit; it is refused,
// never truncated.
var errFileTooLarge = errors.New("file too large")

// errNotRegular means a name read without following links is a link or
// not a regular file.
var errNotRegular = errors.New("not a regular file")

// readInRoot reads the regular file name inside root, at most limit bytes.
// root confines the open to the directory, so a link in the scanned
// repository or in .creep cannot point the read elsewhere, and the open does
// not block on a FIFO.
func readInRoot(root *os.Root, name string, limit int64) ([]byte, error) {
	f, info, err := openRegularInRoot(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readLimited(f, info, limit)
}

// readInRootNoFollow is readInRoot that refuses a final link (a symbolic
// link, a junction or another reparse point) instead of following it, as
// git refuses a linked .gitignore (v0.6 release pentest). Lstat decides,
// and the opened file must be the one Lstat saw, so a link swapped in
// between is refused too. A missing name keeps fs.ErrNotExist.
func readInRootNoFollow(root *os.Root, name string, limit int64) ([]byte, error) {
	link, err := recoverStat(root.Lstat)(name)
	if err != nil {
		return nil, err
	}
	if !link.Mode().IsRegular() {
		return nil, errNotRegular
	}
	f, info, err := openNoFollowed(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if !os.SameFile(link, info) {
		return nil, errNotRegular
	}
	return readLimited(f, info, limit)
}

// openNoFollowed is the open after the Lstat of readInRootNoFollow; a
// test swaps the file in between through it.
var openNoFollowed = openRegularInRoot

// readLimited reads f whole, refusing more than limit bytes.
func readLimited(f *os.File, info os.FileInfo, limit int64) ([]byte, error) {
	if info.Size() > limit {
		return nil, errFileTooLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errFileTooLarge
	}
	return data, nil
}

// readHeadInRoot reads at most n bytes from the start of the regular file
// name inside root, with the same confinement as readInRoot.
func readHeadInRoot(root *os.Root, name string, n int64) ([]byte, error) {
	f, _, err := openRegularInRoot(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n))
}

// openRegularInRoot opens name inside root without blocking, refuses
// anything but a regular file, then restores blocking reads.
func openRegularInRoot(root *os.Root, name string) (*os.File, os.FileInfo, error) {
	f, err := openInRoot(root, name)
	if err != nil {
		return nil, nil, err
	}
	info, err := requireRegular(f)
	if err == nil {
		err = restoreBlocking(f)
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, info, nil
}
