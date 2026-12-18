package selfupdate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ErrLocked means another creep process holds the update lock.
var ErrLocked = errors.New("another creep update is running")

// staleLock is how old a lock must be before another process takes it
// over as left behind by a crash: past the longest update (10 minutes).
// A lock as far in the future is taken over too, so a clock set back
// cannot block updates for good.
const staleLock = 30 * time.Minute

// lockName is the lock file in the update directory.
const lockName = "update.lock"

// Due reports whether the update check is due: the stamp file is missing,
// older than every, or dated in the future (a clock set back must not stop
// checks for good).
func Due(stamp string, now time.Time, every time.Duration) bool {
	info, err := os.Lstat(stamp)
	if err != nil || !info.Mode().IsRegular() {
		return true
	}
	age := now.Sub(info.ModTime())
	return age < 0 || age >= every
}

// Touch records a check at now, whatever its outcome, so a failing network
// is not retried on every command.
func Touch(stamp string, now time.Time) error {
	f, err := os.OpenFile(stamp, os.O_WRONLY|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("update stamp: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("update stamp: %w", err)
	}
	if err := os.Chtimes(stamp, now, now); err != nil {
		return fmt.Errorf("update stamp: %w", err)
	}
	return nil
}

// Lock takes the update lock in dir: a file created with O_EXCL, so of two
// creep processes that check or update at once only one goes on and the
// other gets ErrLocked (two updates would race on the .bak the rollback
// needs). A lock older than staleLock, or as far in the future, is
// taken over; anything at the path that is not a regular file is never removed.
// The returned func releases the lock.
func Lock(dir string, now time.Time) (func(), error) {
	path := filepath.Join(dir, lockName)
	for range 2 {
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			// Dated by the caller's clock, the one takeOverStale compares.
			if err := errors.Join(f.Close(), os.Chtimes(path, now, now)); err != nil {
				_ = os.Remove(path)
				return nil, fmt.Errorf("update lock: %w", err)
			}
			return func() { _ = os.Remove(path) }, nil
		}
		if _, serr := os.Lstat(path); !errors.Is(err, fs.ErrExist) && serr != nil {
			return nil, fmt.Errorf("update lock: %w", err)
		}
		if !takeOverStale(path, now) {
			return nil, ErrLocked
		}
	}
	return nil, ErrLocked
}

// takeOverStale removes a stale lock file and reports whether the caller
// may try to create it again (also when it is already gone).
func takeOverStale(path string, now time.Time) bool {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	age := now.Sub(info.ModTime())
	if age > -staleLock && age < staleLock {
		return false
	}
	err = os.Remove(path)
	return err == nil || errors.Is(err, fs.ErrNotExist)
}
