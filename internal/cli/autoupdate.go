package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/selfupdate"
)

// checkTimeout bounds the latest-release request of the check, a single
// small API request, in notify and auto alike, so an unreachable or
// stalling GitHub delays a command by seconds, not minutes; auto keeps
// updateTimeout only for the download after a newer tag (#745).
const checkTimeout = 15 * time.Second

// noUpdateCheck are the commands the update check never runs before:
// mcp (its stdout is the protocol and its client reads the scan, ADR 0027),
// update (it is the update), version (creep update runs it on the new
// binary) and help.
var noUpdateCheck = map[string]bool{"mcp": true, "update": true, "version": true, "help": true}

// updateMode is the update.mode a command runs the check with, or "off":
// never in CI, never for noUpdateCheck, never when the config does not
// load (the command itself reports why), and only from the operator's
// layers, since a project file setting update.* fails to load (ADR 0047).
func updateMode(cmd string, r *config.Resolved, err error, getenv func(string) string) string {
	if noUpdateCheck[cmd] || err != nil || r == nil || getenv == nil || config.InCI(getenv) {
		return "off"
	}
	return r.Config.Update.Mode
}

// checkForUpdate runs the opt-in update check before a command starts,
// never during one: at most once every update.every_days, notify prints
// one line when a newer release exists, auto also runs creep update. A
// failure is a warning; the command's exit code never changes.
func checkForUpdate(cmd string, e env) {
	if e.deps.updater == nil || e.deps.updateDir == nil {
		return
	}
	r, err := loadConfig(e.opts)
	mode := updateMode(cmd, r, err, e.deps.getenv)
	if mode == "off" {
		return
	}
	log := newStderrLog(e.stderr, r.Config.Log.Level)
	dir, err := e.deps.updateDir()
	if err != nil {
		warnUpdate(log.warn(), err)
		return
	}
	now := e.clock()
	// Another creep process checking or updating now: this one skips.
	unlock, err := selfupdate.Lock(dir, now)
	if err != nil {
		if !errors.Is(err, selfupdate.ErrLocked) {
			warnUpdate(log.warn(), err)
		}
		return
	}
	defer unlock()
	stamp := filepath.Join(dir, "last-check")
	if !selfupdate.Due(stamp, now, time.Duration(r.Config.Update.EveryDays)*24*time.Hour) {
		return
	}
	// Stamped first: a check that fails is not retried before the next
	// period, so an offline machine is not slowed down on every command.
	if err := selfupdate.Touch(stamp, now); err != nil {
		warnUpdate(log.warn(), err)
		return
	}
	u, err := e.deps.updater()
	if err != nil {
		warnUpdate(log.warn(), err)
		return
	}
	defer u.close()
	runUpdateCheck(e, log, u, mode)
}

func runUpdateCheck(e env, log stderrLog, u updater, mode string) {
	current := runningVersion(e)
	if mode == "notify" {
		ctx, cancel := context.WithTimeout(e.parent(), checkTimeout)
		defer cancel()
		tag, err := selfupdate.Latest(ctx, u.deps)
		if err != nil {
			warnUpdate(log.warn(), err)
			return
		}
		if selfupdate.Newer(tag, current) {
			fmt.Fprintf(log.info(), "creep: notice: creep %s is out (this is %s); run creep update\n", escapeControl(tag), escapeControl(current))
		}
		return
	}
	ctx, cancel := context.WithTimeout(e.parent(), updateTimeout)
	defer cancel()
	opts := updateOptions(false)
	opts.Current = current
	opts.CheckTimeout = checkTimeout
	res, err := selfupdate.Run(ctx, u.deps, opts)
	var managed *selfupdate.ManagedError
	switch {
	case errors.As(err, &managed):
		fmt.Fprintf(log.info(), "creep: notice: update.mode auto: %s\n", escapeControl(err.Error()))
	case err != nil:
		warnUpdate(log.warn(), err)
	case !res.UpToDate:
		fmt.Fprintf(log.info(), "creep: notice: updated %s to %s (verified); this command still runs %s\n", escapeControl(res.From), escapeControl(res.To), escapeControl(res.From))
	}
}

func warnUpdate(w io.Writer, err error) {
	fmt.Fprintf(w, "creep: warning: update check: %s\n", escapeControl(err.Error()))
}

// clock is the injected clock (deps.now), else time.Now.
func (e env) clock() time.Time {
	if e.deps.now != nil {
		return e.deps.now()
	}
	return time.Now()
}

// runningVersion is the version of the running build: the stamp a test
// injects (deps.build), else buildinfo's.
func runningVersion(e env) string {
	if e.deps.build != nil {
		return e.deps.build().version
	}
	return updateOptions(false).Current
}
