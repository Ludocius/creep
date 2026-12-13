//go:build windows

package sandbox

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/repofile"
)

// noNetworkStat wraps a stat-like call and fails the test when it is given
// a device or UNC path (after a \\?\ or \??\ prefix, anything but a drive
// letter): on Windows that call alone would open an SMB session to the
// host, so the call is not made.
func noNetworkStat[T any](t *testing.T, call func(string) (T, error)) func(string) (T, error) {
	t.Helper()
	return func(p string) (T, error) {
		if isNetworkSpelling(p) {
			t.Errorf("stat of device or network path %q", p)
			var zero T
			return zero, fs.ErrNotExist
		}
		return call(p)
	}
}

func isNetworkSpelling(p string) bool {
	for _, prefix := range []string{`\\?\`, `\??\`, `//?/`} {
		if len(p) >= len(prefix) && strings.EqualFold(p[:len(prefix)], prefix) {
			rest := p[len(prefix):]
			return len(rest) < 2 || rest[1] != ':'
		}
	}
	return len(p) >= 2 && (p[0] == '\\' || p[0] == '/') && (p[1] == '\\' || p[1] == '/')
}

// Security (#527): Detect's lookup skips a device or UNC PATH entry before
// anything in it is stat'ed, and the runtime comes from the next entry, or
// is not found.
func TestLocateSkipsNetworkPathEntries(t *testing.T) {
	docker := fakeBin(t, "docker")
	bin, repo := filepath.Dir(docker), t.TempDir()
	tests := []struct {
		name, path string
		want       Reason
	}{
		{"UNC entry first", `\\creep-test-host\share;` + bin, ReasonOK},
		{"verbatim UNC entry", `\\?\UNC\creep-test-host\share;` + bin, ReasonOK},
		{"forward-slash UNC entry", `//creep-test-host/share;` + bin, ReasonOK},
		{"device entry", `\\.\pipe\creep;` + bin, ReasonOK},
		{"backslash root entry joins to a UNC host", `\;` + bin, ReasonOK},
		{"GLOBALROOT Mup entry", `\\?\GLOBALROOT\Device\Mup\creep-test-host\share;` + bin, ReasonOK},
		{"verbatim drive entry", `\\?\` + bin, ReasonOK},
		{"only UNC entries", `\\creep-test-host\share;\\?\UNC\creep-second-host\share`, ReasonNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pfs := repofile.PathFS{
				Stat:     noNetworkStat(t, os.Stat),
				Lstat:    noNetworkStat(t, os.Lstat),
				Readlink: noNetworkStat(t, os.Readlink),
			}
			env := map[string]string{"PATH": tt.path}
			p := prober{look: pathLook(pfs, func(k string) string { return env[k] })}
			got, reason := p.locate("docker", repo)
			if reason != tt.want {
				t.Fatalf("locate = %q, %s; want %s", got, reason, tt.want)
			}
			if tt.want == ReasonOK && !sameFile(t, got, docker) {
				t.Errorf("locate = %q, want %q", got, docker)
			}
		})
	}
}

func sameFile(t *testing.T, a, b string) bool {
	t.Helper()
	ai, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	bi, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(ai, bi)
}
