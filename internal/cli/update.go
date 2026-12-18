package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Ludocius/creep/internal/buildinfo"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/gateway/sigstore"
	"github.com/Ludocius/creep/internal/selfupdate"
)

// updateTimeout bounds a whole creep update: the API answer, three
// downloads (the archive is about 15 MB) and the new binary's version run.
const updateTimeout = 10 * time.Minute

// updater is creep update's network side, opened per run.
type updater struct {
	deps  selfupdate.Deps
	dir   string // the update directory: egress.log, the lock, the stamp
	close func()
}

// logged is the egress.log the requests are recorded in.
func (u updater) logged() string {
	return filepath.Join(u.dir, "egress.log")
}

// updateDir is <user cache>/creep/update: the user-level egress.log of
// release requests and the stamp of the last update check.
func updateDir() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(cache) {
		return "", fmt.Errorf("update: no absolute user cache directory: %w", errors.Join(err, errors.New("unusable path")))
	}
	dir := filepath.Join(cache, "creep", "update")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("update: %w", err)
	}
	return dir, nil
}

// openUpdater wires selfupdate to the gateway: every request goes through
// the release client (fixed GitHub hosts) and is logged in the user-level
// egress.log; verification uses the Sigstore root pinned in the binary.
func openUpdater() (updater, error) {
	dir, err := updateDir()
	if err != nil {
		return updater{}, err
	}
	root, err := sigstore.PublicGood()
	if err != nil {
		return updater{}, err
	}
	client, err := gateway.NewReleaseClient()
	if err != nil {
		return updater{}, err
	}
	log, err := gateway.OpenReleaseLog(dir)
	if err != nil {
		return updater{}, err
	}
	fetch := func(ctx context.Context, url string, max int64) ([]byte, error) {
		return log.FetchRelease(ctx, client, url, "update", max)
	}
	return updater{
		deps:  selfupdate.Deps{Fetch: fetch, Root: root, Probe: gateway.ProbeRelease, CheckTarget: gateway.CheckReleaseTarget},
		dir:   dir,
		close: func() { client.CloseIdleConnections(); _ = log.Close() },
	}, nil
}

// checkUpdateFlag keeps --from-untagged to creep update.
func checkUpdateFlag(command string, o globalOptions) error {
	if o.fromUntagged && command != "update" {
		return fmt.Errorf("--from-untagged changes only update, not %s", command)
	}
	return nil
}

// runUpdate is creep update: exit 0 when the binary was replaced or is
// already the latest release, 3 when anything stopped it, with nothing
// replaced.
func runUpdate(e env, args []string) int {
	if len(args) > 0 {
		fmt.Fprintf(e.stderr, "creep update: unexpected arguments: %q\n", args)
		return exitcode.ConfigError
	}
	if e.deps.updater == nil {
		printError(e.stderr, "creep update", errors.New("updates are not available in this build"))
		return exitcode.ModelOrSandbox
	}
	u, err := e.deps.updater()
	if err != nil {
		printError(e.stderr, "creep update", err)
		return exitcode.ModelOrSandbox
	}
	defer u.close()
	unlock, err := selfupdate.Lock(u.dir, e.clock())
	if err != nil {
		printError(e.stderr, "creep update", err)
		return exitcode.ModelOrSandbox
	}
	defer unlock()
	ctx, cancel := context.WithTimeout(e.parent(), updateTimeout)
	defer cancel()
	res, err := selfupdate.Run(ctx, u.deps, updateOptions(e.opts.fromUntagged))
	if err != nil {
		printError(e.stderr, "creep update", err)
		fmt.Fprintf(e.stderr, "creep update: nothing was replaced; requests are in %s\n", escapeControl(u.logged()))
		return exitcode.ModelOrSandbox
	}
	printUpdated(e, res, u.logged())
	return exitcode.OK
}

func printUpdated(e env, res selfupdate.Result, logged string) {
	if res.UpToDate {
		fmt.Fprintf(e.stdout, "creep %s is the latest release\n", escapeControl(res.From))
		return
	}
	fmt.Fprintf(e.stdout, "creep updated %s to %s (signature, digest and version verified)\nbinary: %s\nprevious: %s\negress log: %s\n",
		escapeControl(res.From), escapeControl(res.To), escapeControl(res.Path), escapeControl(res.Backup), escapeControl(logged))
}

// updateOptions describes the running binary.
func updateOptions(fromUntagged bool) selfupdate.Options {
	exe, _ := os.Executable() // an error leaves "", which Run refuses
	home, _ := os.UserHomeDir()
	return selfupdate.Options{
		Current: buildinfo.Get().Version, Exe: exe, FromUntagged: fromUntagged,
		GoInstalled: buildinfo.FromModuleProxy(), GOOS: runtime.GOOS, GOARCH: runtime.GOARCH,
		Getenv: os.Getenv, Home: home,
	}
}
