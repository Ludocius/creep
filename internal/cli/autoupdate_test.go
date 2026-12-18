package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/selfupdate"
)

// TestCheckForUpdate drives the opt-in check end to end through a real
// command with an injected clock, a fake release host and a private update
// directory (ADR 0047 part 3, tester T2 and T4): at most one request per
// update.every_days, a failure stamps the period too and is only a
// warning, nothing in CI or when off, nothing while another creep holds
// the lock, and the command's exit code and stdout never change.
func TestCheckForUpdate(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	tests := []struct {
		name      string
		mode      string
		latest    string
		lastCheck time.Duration // before now; 0 means never checked
		ci        bool
		locked    bool
		logLevel  string
		fetches   int
		stderr    string // wanted in stderr; "" wants no update line
	}{
		{name: "newer release", mode: "notify", latest: "v9.9.9", fetches: 1, stderr: "creep: notice: creep v9.9.9 is out (this is v0.11.0); run creep update"},
		{name: "same release", mode: "notify", latest: "v0.11.0", fetches: 1},
		{name: "checked a day ago", mode: "notify", latest: "v9.9.9", lastCheck: day},
		{name: "checked a period ago", mode: "notify", latest: "v9.9.9", lastCheck: 7 * day, fetches: 1, stderr: "is out"},
		{name: "release host unreachable", mode: "notify", fetches: 1, stderr: "creep: warning: update check:"},
		{name: "off", mode: "off", latest: "v9.9.9"},
		{name: "in CI", mode: "notify", latest: "v9.9.9", ci: true},
		{name: "another creep holds the lock", mode: "notify", latest: "v9.9.9", locked: true},
		{name: "notices hidden by --log-level warn", mode: "notify", latest: "v9.9.9", logLevel: "warn", fetches: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir, cfg := t.TempDir(), filepath.Join(t.TempDir(), "c.yaml")
			if err := os.WriteFile(cfg, []byte("update:\n  mode: "+tt.mode+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			stamp := filepath.Join(dir, "last-check")
			if tt.lastCheck > 0 {
				if err := selfupdate.Touch(stamp, now.Add(-tt.lastCheck)); err != nil {
					t.Fatal(err)
				}
			}
			if tt.locked {
				if _, err := selfupdate.Lock(dir, now); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"config", "explain", "--config", cfg}
			if tt.logLevel != "" {
				args = append(args, "--log-level", tt.logLevel)
			}
			fake := &fakeUpdater{dir: dir, latest: tt.latest}
			env := map[string]string{}
			if tt.ci {
				env["CI"] = "true"
			}
			deps := scanDeps{
				updater: fake.open, updateDir: func() (string, error) { return dir, nil },
				now: func() time.Time { return now }, getenv: func(k string) string { return env[k] },
				build: func() buildStamp { return buildStamp{version: "v0.11.0", built: now, dated: true} },
			}
			var stdout, stderr, plainOut, plainErr bytes.Buffer
			code := runWith(args, &stdout, &stderr, deps)
			plain := runWith(args, &plainOut, &plainErr, scanDeps{getenv: deps.getenv})
			if code != plain || stdout.String() != plainOut.String() {
				t.Fatalf("exit %d and stdout changed by the check (without it: %d)", code, plain)
			}
			if len(fake.fetched) != tt.fetches {
				t.Fatalf("requests %v, want %d", fake.fetched, tt.fetches)
			}
			checkUpdateLines(t, stderr.String(), tt.stderr)
			if tt.fetches > 0 && selfupdate.Due(stamp, now.Add(6*day), 7*day) {
				t.Fatal("a check did not stamp the period")
			}
		})
	}
}

func checkUpdateLines(t *testing.T, stderr, want string) {
	t.Helper()
	has := strings.Contains(stderr, "update check") || strings.Contains(stderr, "is out")
	if want == "" && has {
		t.Fatalf("stderr %q has an update line", stderr)
	}
	if want != "" && !strings.Contains(stderr, want) {
		t.Fatalf("stderr %q, want %q", stderr, want)
	}
}

// TestUpdateCommandWaitsForTheLock refuses a second creep update while
// another holds the lock, before any request (tester T4).
func TestUpdateCommandWaitsForTheLock(t *testing.T) {
	fake := &fakeUpdater{dir: t.TempDir(), latest: "v9.9.9"}
	if _, err := selfupdate.Lock(fake.dir, time.Now()); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := runWith([]string{"update", "--from-untagged"}, &stdout, &stderr, scanDeps{updater: fake.open})
	if code != 3 || !strings.Contains(stderr.String(), "another creep update is running") || len(fake.fetched) != 0 {
		t.Fatalf("exit %d, stderr %q, requests %v", code, stderr.String(), fake.fetched)
	}
}

// TestUpdateCheckBoundsTheLatestRequest holds the check's latest-release
// request to checkTimeout in auto as in notify, so a stalling GitHub delays
// a command by seconds, and leaves auto's longer bound to the downloads
// after a newer tag (pentester P1, #745).
func TestUpdateCheckBoundsTheLatestRequest(t *testing.T) {
	tests := []struct {
		mode      string
		downloads bool
	}{
		{mode: "notify"},
		{mode: "auto", downloads: true},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			dir, cfg := t.TempDir(), filepath.Join(t.TempDir(), "c.yaml")
			if err := os.WriteFile(cfg, []byte("update:\n  mode: "+tt.mode+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			fake := &fakeUpdater{dir: dir, latest: "v9.9.9"}
			deps := scanDeps{
				updater: fake.open, updateDir: func() (string, error) { return dir, nil },
				getenv: func(string) string { return "" },
				build:  func() buildStamp { return buildStamp{version: "v0.11.0", built: time.Now(), dated: true} },
			}
			var stdout, stderr bytes.Buffer
			runWith([]string{"config", "explain", "--config", cfg}, &stdout, &stderr, deps)
			if len(fake.fetched) == 0 || !strings.HasSuffix(fake.fetched[0], "/releases/latest") {
				t.Fatalf("requests %v, stderr %q; want the latest release first", fake.fetched, stderr.String())
			}
			if left, ok := fake.left[fake.fetched[0]]; !ok || left > checkTimeout {
				t.Fatalf("latest request bounded %v (%v), want at most %v", ok, left, checkTimeout)
			}
			if got := len(fake.fetched) > 1; got != tt.downloads {
				t.Fatalf("requests %v, want downloads %v", fake.fetched, tt.downloads)
			}
			for _, url := range fake.fetched[1:] {
				if fake.left[url] <= checkTimeout {
					t.Fatalf("download %s bounded by the check (%v left)", url, fake.left[url])
				}
			}
		})
	}
}
