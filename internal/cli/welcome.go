package cli

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/Ludocius/creep/internal/buildinfo"
	"github.com/Ludocius/creep/internal/termview"
)

// welcomeMarker is the empty file that says this user has seen the banner.
// It holds nothing and is never sent anywhere.
const welcomeMarker = "welcome"

// welcome prints the banner on stderr, once per user, before a command that
// talks to a model does anything else (#809). Anything in the way of it, a
// marker that cannot be written included, prints nothing and fails nothing.
func welcome(cmd string, args []string, e env) {
	banner := termview.Banner(e.deps.termStyle(e.stderr), buildinfo.Get().Version)
	if banner == "" || !talksToModel(cmd, args, e.opts) || !firstUse() {
		return
	}
	_, _ = io.WriteString(e.stderr, banner)
}

// talksToModel leaves out creep mcp, whose user is an agent, and a run that
// asked for a quiet stderr.
func talksToModel(cmd string, args []string, o globalOptions) bool {
	if o.replay || o.logLevel == "warn" || o.logLevel == "error" {
		return false
	}
	switch cmd {
	case "scan", "resume", "doctor", "bench":
		return true
	case "recipe":
		return len(args) > 0 && args[0] == "test"
	}
	return false
}

// firstUse records this user's first use and reports whether this was it.
// A user with stored consent or a config file is not new. The marker is
// created with O_EXCL inside the consent store's directory, held open as a
// root, so no planted link is followed, and of two commands at once one
// wins.
func firstUse() bool {
	consent := userFile("consent.json")
	if !filepath.IsAbs(consent) {
		return false // no user directory, or one the scanned repository could hold
	}
	if config, ok := userConfigPath(); !missing(consent) || (ok && !missing(config)) {
		return false
	}
	dir := filepath.Dir(consent)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	if info, err := os.Lstat(dir); err != nil || info.Mode().Type() != fs.ModeDir {
		return false
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false
	}
	defer root.Close()
	f, err := root.OpenFile(welcomeMarker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false
	}
	return f.Close() == nil
}

func missing(path string) bool {
	_, err := os.Lstat(path)
	return os.IsNotExist(err)
}
