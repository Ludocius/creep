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
	return lock(dir, now, func() {})
}

// lock is Lock with staleSeen, which runs between seeing a lock stale and
// taking it over: the window in which another taker can win. Lock passes a
// no-op; a test passes a step of its own to replay that race.
func lock(dir string, now time.Time, staleSeen func()) (func(), error) {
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
		if !takeOverStale(path, now, staleSeen) {
			return nil, ErrLocked
		}
	}
	return nil, ErrLocked
}

// takeOverStale removes a stale lock file and reports whether the caller
// may try to create it again (also when it is already gone). Only the
// holder of the takeover guard, itself an O_EXCL file, removes a lock, and
// only after looking at it again under the guard: two takers that both saw
// the old lock stale cannot both remove it, nor can the second remove the
// fresh lock the first created (tester T7). A taker that finds the guard
// held gives up, as when the lock is held.
func takeOverStale(path string, now time.Time, staleSeen func()) bool {
	if !lockIsStale(path, now) {
		return lockGone(path)
	}
	staleSeen()
	guard := path + ".takeover"
	f, err := os.OpenFile(guard, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		// A guard left by a crash is cleared for the next run.
		if lockIsStale(guard, now) {
			_ = os.Remove(guard)
		}
		return false
	}
	defer func() { _ = os.Remove(guard) }()
	if err := errors.Join(f.Close(), os.Chtimes(guard, now, now)); err != nil {
		return false
	}
	if !lockIsStale(path, now) {
		return lockGone(path)
	}
	err = os.Remove(path)
	return err == nil || errors.Is(err, fs.ErrNotExist)
}

// lockIsStale reports a regular lock file dated staleLock or more away
// from now; anything else (missing, fresh, not a regular file) is not.
func lockIsStale(path string, now time.Time) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	age := now.Sub(info.ModTime())
	return age <= -staleLock || age >= staleLock
}

// lockGone reports that nothing is at path, so creating it may be retried.
func lockGone(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}
