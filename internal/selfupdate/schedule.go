package selfupdate

import (
	"fmt"
	"os"
	"time"
)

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
