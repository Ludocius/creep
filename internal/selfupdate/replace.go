package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// install writes binary beside real, checks it reports tag, and swaps it
// in, keeping the old binary as real+".bak". It returns the backup path.
func install(ctx context.Context, d Deps, real string, binary []byte, tag string) (string, error) {
	tmp, err := writeTemp(real, binary)
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(tmp) }() // gone after a successful rename
	got, err := d.Probe(ctx, tmp)
	if err != nil {
		return "", err
	}
	if got != tag {
		return "", fmt.Errorf("%w: the new binary reports %q, not %s", ErrRelease, printable(got), tag)
	}
	return swap(real, tmp)
}

// writeTemp creates a new file in real's directory (same filesystem, so
// the rename is atomic) with exclusive create, never an existing name or a
// link, and writes binary to it.
func writeTemp(real string, binary []byte) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(real), ".creep-update-*"+filepath.Ext(real))
	if err != nil {
		return "", fmt.Errorf("write the new binary: %w", err)
	}
	name := f.Name()
	_, werr := f.Write(binary)
	serr := f.Sync()
	cerr := f.Close()
	// An installed program is readable and executable by all, as the
	// release archive ships it; CheckTarget already refused a shared
	// directory, and the mode grants no write to group or others.
	if err := errors.Join(werr, serr, cerr, os.Chmod(name, 0o755)); err != nil { //nolint:gosec // G302: see above
		_ = os.Remove(name)
		return "", fmt.Errorf("write the new binary: %w", err)
	}
	return name, nil
}

// swap renames real to real.bak, then tmp to real, and renames the backup
// back if the second rename fails. Both are renames in one directory, which
// also works on Windows for a running .exe.
func swap(real, tmp string) (string, error) {
	bak := real + ".bak"
	if err := os.Remove(bak); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("remove the old backup %s: %w", bak, err)
	}
	if err := os.Rename(real, bak); err != nil {
		return "", fmt.Errorf("keep the old binary as %s: %w", bak, err)
	}
	if err := os.Rename(tmp, real); err != nil {
		if rerr := os.Rename(bak, real); rerr != nil {
			return "", fmt.Errorf("install the new binary: %w; restoring the old one also failed, it is at %s: %w", err, bak, rerr)
		}
		return "", fmt.Errorf("install the new binary (the old one is back in place): %w", err)
	}
	return bak, nil
}
