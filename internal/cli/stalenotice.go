package cli

import (
	"fmt"
	"time"

	"github.com/Ludocius/creep/internal/buildinfo"
	"github.com/Ludocius/creep/internal/config"
)

const (
	// staleAfter is how old a release build may be before scan, doctor
	// and version say newer releases may exist (#730). creep released
	// about monthly, so 60 days is two releases behind.
	staleAfter = 60 * 24 * time.Hour
	// releasesURL is printed, never opened: the notice makes no network
	// call (invariant 5).
	releasesURL = "https://github.com/Ludocius/creep/releases"
)

// buildStamp is what the staleness notice knows about the running build.
type buildStamp struct {
	version string
	built   time.Time
	dated   bool // false when the build carries no date (go install)
}

// currentBuild is the stamp of the running binary.
func currentBuild() buildStamp {
	built, dated := buildinfo.Built()
	return buildStamp{version: buildinfo.Get().Version, built: built, dated: dated}
}

// staleNotice says why the build may be behind the latest release, or ""
// when it is a release no older than staleAfter. It is offline: the only
// inputs are the binary's own stamp and the clock.
func staleNotice(b buildStamp, now time.Time) string {
	if !buildinfo.Tagged(b.version) {
		return fmt.Sprintf("creep %s is not a tagged release and may be behind the latest one: %s", b.version, releasesURL)
	}
	if !b.dated {
		return fmt.Sprintf("creep %s carries no build date (go install embeds none), so it cannot tell its age; newer releases may exist: %s", b.version, releasesURL)
	}
	age := now.Sub(b.built)
	if age <= staleAfter {
		return ""
	}
	return fmt.Sprintf("creep %s is %d days old; newer releases may exist: %s", b.version, int(age/(24*time.Hour)), releasesURL)
}

// noticeLevel is the log.level the notice obeys: the resolved one (flag,
// policy, --config or user file; a project file only louder), or the
// flag's alone when the config did not load, so a broken or refused config
// never hides the notice and never fails a command that ignores config.
func noticeLevel(r *config.Resolved, err error, flag string) string {
	if err != nil || r == nil {
		return flag
	}
	return r.Config.Log.Level
}

// noticeStale prints the staleness notice for cmd at info, escaped, so
// --log-level warn or error hides it; a project creep.yaml cannot, since it
// may only make log.level louder (ADR 0001). It never changes the exit
// code. deps.build nil prints nothing (tests that are not about it).
func noticeStale(e env, log stderrLog, cmd string) {
	if e.deps.build == nil {
		return
	}
	now := time.Now
	if e.deps.now != nil {
		now = e.deps.now
	}
	msg := staleNotice(e.deps.build(), now())
	if msg == "" {
		return
	}
	fmt.Fprintf(log.info(), "%s: notice: %s\n", cmd, escapeControl(msg))
}
