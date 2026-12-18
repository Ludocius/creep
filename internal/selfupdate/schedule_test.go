package selfupdate

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestDue spaces update checks: at most once per period, and a stamp dated
// in the future (a clock set back) does not stop checks for good.
func TestDue(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	every := 7 * 24 * time.Hour
	stamp := filepath.Join(t.TempDir(), "last-check")
	if !Due(stamp, now, every) {
		t.Fatal("no stamp: want due")
	}
	tests := []struct {
		name    string
		checked time.Time
		want    bool
	}{
		{"just checked", now, false},
		{"a day ago", now.Add(-24 * time.Hour), false},
		{"a period ago", now.Add(-every), true},
		{"in the future", now.Add(time.Hour), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := Touch(stamp, tt.checked); err != nil {
				t.Fatal(err)
			}
			if got := Due(stamp, now, every); got != tt.want {
				t.Fatalf("Due = %v, want %v", got, tt.want)
			}
		})
	}
	if err := os.Remove(stamp); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(stamp, 0o700); err != nil {
		t.Fatal(err)
	}
	if !Due(stamp, now, every) {
		t.Fatal("a directory as stamp: want due")
	}
}

// TestTouchRefusesAMissingDirectory: a stamp that cannot be written is an
// error, which checkForUpdate reports as a warning and does not retry.
func TestTouchRefusesAMissingDirectory(t *testing.T) {
	if err := Touch(filepath.Join(t.TempDir(), "gone", "last-check"), time.Now()); err == nil {
		t.Fatal("Touch wrote into a missing directory")
	}
}

// TestLock keeps two creep processes from checking or updating at once
// (tester T4): the second gets ErrLocked, a stale or future-dated lock is
// taken over, and something that is not a regular file is never removed.
func TestLock(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name  string
		setup func(t *testing.T, dir string)
		want  error
	}{
		{"free", nil, nil},
		{"held", func(t *testing.T, dir string) { writeLock(t, dir, now.Add(-time.Minute)) }, ErrLocked},
		{"stale", func(t *testing.T, dir string) { writeLock(t, dir, now.Add(-staleLock)) }, nil},
		{"dated in the future", func(t *testing.T, dir string) { writeLock(t, dir, now.Add(time.Hour)) }, nil},
		{"held, by a clock a little ahead", func(t *testing.T, dir string) { writeLock(t, dir, now.Add(time.Minute)) }, ErrLocked},
		{"a directory", func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, lockName), 0o700); err != nil {
				t.Fatal(err)
			}
		}, ErrLocked},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.setup != nil {
				tt.setup(t, dir)
			}
			unlock, err := Lock(dir, now)
			if !errors.Is(err, tt.want) || (err == nil) != (unlock != nil) {
				t.Fatalf("Lock = %v, want %v", err, tt.want)
			}
			if unlock == nil {
				return
			}
			if _, err := Lock(dir, now); !errors.Is(err, ErrLocked) {
				t.Fatalf("second Lock = %v, want ErrLocked", err)
			}
			unlock()
			again, err := Lock(dir, now)
			if err != nil {
				t.Fatalf("Lock after unlock = %v", err)
			}
			again()
		})
	}
	if _, err := Lock(filepath.Join(t.TempDir(), "gone"), now); err == nil || errors.Is(err, ErrLocked) {
		t.Fatalf("Lock in a missing directory = %v, want an error", err)
	}
}

// TestLockOneWinner races several takers: exactly one holds the lock.
func TestLockOneWinner(t *testing.T) {
	dir := t.TempDir()
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Lock(dir, time.Now()); err == nil {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d takers won the lock, want 1", won.Load())
	}
}

// TestLockStaleTakeoverOneWinner races takers over an hour-old lock, each
// seeing it stale: exactly one may win every round (tester T7 saw two, 3
// times in 300 rounds; TestLockStaleTakeoverRace replays that order exactly).
func TestLockStaleTakeoverOneWinner(t *testing.T) {
	// The real clock, as in use: a lock is dated by the file system the
	// instant before Lock stamps it with now.
	now := time.Now()
	for round := range 100 {
		dir := t.TempDir()
		writeLock(t, dir, now.Add(-time.Hour))
		var won atomic.Int32
		var start, done sync.WaitGroup
		start.Add(1)
		for range 8 {
			done.Add(1)
			go func() {
				defer done.Done()
				start.Wait()
				if _, err := Lock(dir, now); err == nil {
					won.Add(1)
				}
			}()
		}
		start.Done()
		done.Wait()
		if won.Load() != 1 {
			t.Fatalf("round %d: %d takers won a stale lock, want 1", round, won.Load())
		}
	}
}

// TestLockStaleTakeoverRace replays tester T7 step by step: B sees the
// lock stale and stops; A takes it over and holds it; B goes on. B must
// not remove A's fresh lock (before the guard, B removed it and both held
// the lock).
func TestLockStaleTakeoverRace(t *testing.T) {
	now := time.Now()
	dir := t.TempDir()
	writeLock(t, dir, now.Add(-time.Hour))
	seen, resume := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	staleSeen = func() {
		if first.CompareAndSwap(false, true) {
			close(seen)
			<-resume
		}
	}
	t.Cleanup(func() { staleSeen = nil })
	errB := make(chan error, 1)
	go func() {
		_, err := Lock(dir, now)
		errB <- err
	}()
	<-seen
	if _, err := Lock(dir, now); err != nil {
		t.Fatalf("A: Lock = %v, want the stale lock", err)
	}
	close(resume)
	if err := <-errB; !errors.Is(err, ErrLocked) {
		t.Fatalf("B: Lock = %v after A took the lock, want ErrLocked", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, lockName)); err != nil {
		t.Fatalf("A's lock is gone: %v", err)
	}
}

func writeLock(t *testing.T, dir string, at time.Time) {
	t.Helper()
	path := filepath.Join(dir, lockName)
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}
