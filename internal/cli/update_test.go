package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/selfupdate"
)

// fakeUpdater counts the requests creep update would send and answers
// the latest-release request with latest ("" fails it).
type fakeUpdater struct {
	dir     string
	latest  string
	fetched []string
	// left is the time each URL's request had before its deadline; a
	// request without one is absent.
	left map[string]time.Duration
}

func (f *fakeUpdater) open() (updater, error) {
	return updater{
		dir: f.dir,
		deps: selfupdate.Deps{
			Fetch: func(ctx context.Context, url string, _ int64) ([]byte, error) {
				f.fetched = append(f.fetched, url)
				if deadline, ok := ctx.Deadline(); ok {
					if f.left == nil {
						f.left = map[string]time.Duration{}
					}
					f.left[url] = time.Until(deadline)
				}
				if f.latest == "" || !strings.HasSuffix(url, "/releases/latest") {
					return nil, errors.New("offline")
				}
				return []byte(`{"tag_name":"` + f.latest + `"}`), nil
			},
			Probe:       func(context.Context, string) (string, error) { return "", errors.New("not run") },
			CheckTarget: func(string) error { return nil },
		},
		close: func() {},
	}, nil
}

// TestUpdateCommand covers creep update's refusals in the CLI: they exit 3
// with nothing replaced, and a test build, which is never a release tag,
// is refused before any request (ADR 0047, threat model U2).
func TestUpdateCommand(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		updater  func() (updater, error)
		wantCode int
		wantErr  string
	}{
		{"unexpected argument", []string{"update", "v0.12.0"}, nil, exitcode.ConfigError, "unexpected arguments"},
		{"--from-untagged elsewhere", []string{"scan", "--from-untagged"}, nil, exitcode.ConfigError, "--from-untagged changes only update"},
		{"no updater", []string{"update"}, nil, exitcode.ModelOrSandbox, "not available"},
		{"updater fails to open", []string{"update"}, func() (updater, error) { return updater{}, errors.New("unsafe egress log path") }, exitcode.ModelOrSandbox, "unsafe egress log path"},
		{"untagged test build", []string{"update"}, (&fakeUpdater{dir: t.TempDir()}).open, exitcode.ModelOrSandbox, "not a release tag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runWith(tt.args, &stdout, &stderr, scanDeps{updater: tt.updater})
			if code != tt.wantCode || !strings.Contains(stderr.String(), tt.wantErr) {
				t.Fatalf("exit %d, stderr %q; want %d and %q", code, stderr.String(), tt.wantCode, tt.wantErr)
			}
			if stdout.Len() != 0 {
				t.Fatalf("stdout = %q, want nothing", stdout.String())
			}
		})
	}
	fake := &fakeUpdater{dir: t.TempDir()}
	var stdout, stderr bytes.Buffer
	runWith([]string{"update"}, &stdout, &stderr, scanDeps{updater: fake.open})
	if len(fake.fetched) != 0 {
		t.Fatalf("untagged build sent %v", fake.fetched)
	}
	if !strings.Contains(stderr.String(), "nothing was replaced") {
		t.Fatalf("stderr %q does not say nothing was replaced", stderr.String())
	}
}

// TestUpdateMode gates the opt-in check (ADR 0047 part 3, threat model U4,
// U5): only the operator's mode, never in CI, never before mcp, update,
// version or help, and never when the config failed to load.
func TestUpdateMode(t *testing.T) {
	cfg := func(mode string) *config.Resolved {
		c := config.Defaults()
		c.Update.Mode = mode
		return &config.Resolved{Config: c}
	}
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	none := env(nil)
	tests := []struct {
		name   string
		cmd    string
		r      *config.Resolved
		err    error
		getenv func(string) string
		want   string
	}{
		{"default is off", "scan", &config.Resolved{Config: config.Defaults()}, nil, none, "off"},
		{"notify before scan", "scan", cfg("notify"), nil, none, "notify"},
		{"auto before doctor", "doctor", cfg("auto"), nil, none, "auto"},
		{"never in CI", "scan", cfg("auto"), nil, env(map[string]string{"CI": "true"}), "off"},
		{"never on GitHub Actions", "scan", cfg("auto"), nil, env(map[string]string{"GITHUB_ACTIONS": "true"}), "off"},
		{"never before mcp", "mcp", cfg("auto"), nil, none, "off"},
		{"never before update", "update", cfg("auto"), nil, none, "off"},
		{"never before version", "version", cfg("auto"), nil, none, "off"},
		{"never on a config error", "scan", cfg("auto"), errors.New("project file sets update.mode"), none, "off"},
		{"never without an environment", "scan", cfg("auto"), nil, nil, "off"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := updateMode(tt.cmd, tt.r, tt.err, tt.getenv); got != tt.want {
				t.Fatalf("updateMode = %q, want %q", got, tt.want)
			}
		})
	}
}
