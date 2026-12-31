package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/gateway"
)

const tagline = "finds the flaws hiding in your code"

// markerPath is where the marker goes for the test's isolated user.
func markerPath(t *testing.T) string {
	t.Helper()
	path := userFile(welcomeMarker)
	if path == "" {
		t.Skip("no user config directory")
	}
	return path
}

// Acceptance (#809): the banner prints once per user, before anything else,
// so before the consent prompt, and its marker is an empty private file.
func TestBannerOncePerUser(t *testing.T) {
	cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
	deps := liveDeps(fakeDeps(&fakeModel{}, calibrate.TierM))
	connect := deps.connect
	deps.connect = func(r *config.Resolved, dir string, stderr io.Writer) (modelLink, error) {
		link, err := connect(r, dir, stderr)
		send, asked := link.send, false
		ask := holdPrompt(stderr, func(string) (bool, error) { _, err := io.WriteString(stderr, "[y/N] "); return true, err })
		link.send = func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
			if !asked {
				asked = true
				_, _ = ask("")
			}
			return send(ctx, c)
		}
		return link, err
	}
	_, _, first := runScanWith(deps, "scan", "--config", cfg)
	if !strings.HasPrefix(stripColor(first), "  ████████  ████████") || strings.Index(first, tagline) > strings.Index(first, "[y/N]") || !strings.Contains(first, "[y/N]") {
		t.Errorf("first run:\n%q", first)
	}
	info, err := os.Lstat(markerPath(t))
	if err != nil || info.Size() != 0 || !info.Mode().IsRegular() || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Errorf("marker %v, %v", info, err)
	}
	if _, _, second := runScanWith(deps, "scan", "--config", cfg); strings.Contains(second, tagline) {
		t.Error("the banner printed twice")
	}
}

// Protection (#809): no banner, and no marker, for anyone it is not for.
func TestNoBanner(t *testing.T) {
	write := func(path string) func(*testing.T) {
		return func(t *testing.T) {
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			mustWrite(t, path, "")
		}
	}
	full := termInfo{tty: true, ansi: true, utf8: true}
	tests := []struct {
		name  string
		args  []string
		info  termInfo
		env   map[string]string
		setup func(*testing.T)
	}{
		{"pipe", []string{"scan"}, termInfo{}, nil, nil},
		{"no ANSI", []string{"scan"}, termInfo{tty: true}, nil, nil},
		{"CI", []string{"scan"}, full, map[string]string{"CI": "true"}, nil},
		{"narrow", []string{"scan"}, full, map[string]string{"COLUMNS": "40"}, nil},
		{"mcp", []string{"mcp", "extra"}, full, nil, nil},
		{"no model", []string{"version"}, full, nil, nil},
		{"recipe lint", []string{"recipe", "lint", "x"}, full, nil, nil},
		{"replay", []string{"scan", "--replay"}, full, nil, nil},
		{"quiet", []string{"scan", "--log-level", "error"}, full, nil, nil},
		{"help", []string{"scan", "--help"}, full, nil, nil},
		{"has consent", []string{"scan"}, full, nil, func(t *testing.T) { write(userFile("consent.json"))(t) }},
		{"has a config", []string{"scan"}, full, nil, func(t *testing.T) { p, _ := userConfigPath(); write(p)(t) }},
		{"creep directory is a file", []string{"scan"}, full, nil, func(t *testing.T) { write(filepath.Dir(userFile("x")))(t) }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scanRepo(t, nil, "")
			if tt.setup != nil {
				tt.setup(t)
			}
			deps := noModelDeps
			deps.terminal = func(io.Writer) termInfo { return tt.info }
			deps.getenv = ciEnv(tt.env)
			_, _, stderr := runScanWith(deps, tt.args...)
			if strings.Contains(stderr, tagline) {
				t.Errorf("banner printed:\n%s", stderr)
			}
			if _, err := os.Lstat(markerPath(t)); err == nil {
				t.Error("a marker was written")
			}
		})
	}
}

// creep scan 2>/dev/null shows no banner, so it must not count as the first
// use: the null device is a character device, but no terminal.
func TestNoMarkerWithStderrDiscarded(t *testing.T) {
	cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
	t.Setenv("TERM", "xterm")
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	runWith([]string{"scan", "--config", cfg}, io.Discard, null, fakeDeps(&fakeModel{}, calibrate.TierM))
	if _, err := os.Lstat(markerPath(t)); err == nil {
		t.Error("a marker was written for a banner nobody saw")
	}
}

// Protection (#809): a link planted at the marker, or at its directory, is
// never followed.
func TestBannerFollowsNoLink(t *testing.T) {
	for _, tt := range []struct{ name, link, target string }{{"marker", welcomeMarker, "target"}, {"directory", "", "."}} {
		t.Run(tt.name, func(t *testing.T) {
			isolateUserConfig(t)
			outside, dir := t.TempDir(), filepath.Dir(markerPath(t))
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, tt.link)), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(outside, tt.target), filepath.Join(dir, tt.link)); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
			if firstUse() {
				t.Error("a link counted as a written marker")
			}
			if entries, _ := os.ReadDir(outside); len(entries) != 0 {
				t.Errorf("written through the link: %v", entries)
			}
		})
	}
}

// The look: ASCII without Unicode, the two e green, and no color with
// NO_COLOR.
func TestBannerLook(t *testing.T) {
	ascii := banner(termStyle{}, "v0.15.0")
	if !strings.HasPrefix(ascii, "  ########  ########  ########  ########  ########\n  ##        ##    ##  ##") || !strings.HasSuffix(ascii, tagline+"    v0.15.0\n\n") {
		t.Errorf("ASCII banner:\n%s", ascii)
	}
	for l := range strings.Lines(ascii) {
		if columns(strings.TrimSpace(l)) >= bannerWidth {
			t.Errorf("line wider than bannerWidth: %q", l)
		}
	}
	colored := banner(termStyle{color: true, unicode: true}, "v0.15.0")
	if n := strings.Count(colored, green); n != 10 {
		t.Errorf("%d green letters rows, want the two e in five rows", n)
	}
}
