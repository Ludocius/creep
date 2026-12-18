package gateway

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// probeMode reads the fake release binary's behavior from its own name:
// ProbeRelease passes no environment, so the name is the only channel.
func probeMode(arg0 string) (string, bool) {
	base := strings.TrimSuffix(filepath.Base(arg0), ".exe")
	return strings.CutPrefix(base, "creep-probe-")
}

// fakeProbe is a release binary answering "version".
func fakeProbe(mode string) int {
	if len(os.Args) < 2 || os.Args[1] != "version" {
		return 2
	}
	switch mode {
	case "ok":
		fmt.Println("creep v9.9.9\ncommit: abc\ngo: go1.27")
	case "garbage":
		fmt.Println("not creep")
	case "flood":
		_, _ = io.WriteString(os.Stdout, strings.Repeat("x", maxProbeOutput+10))
	case "env":
		var names []string
		for _, kv := range os.Environ() {
			name, _, _ := strings.Cut(kv, "=")
			names = append(names, name)
		}
		fmt.Printf("creep env-%s\n", strings.Join(names, ","))
	default:
		return 1
	}
	return 0
}

// probeEnv is what a program started with no environment sees: os/exec
// adds only SYSTEMROOT on Windows, which Windows programs need to start.
func probeEnv() string {
	if runtime.GOOS == "windows" {
		return "SYSTEMROOT"
	}
	return ""
}

// fakeRelease copies the test binary under a probe name into dir.
func fakeRelease(t *testing.T, dir, mode string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "creep-probe-"+mode)
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(name, data, 0o700); err != nil { //nolint:gosec // G306: the fake release binary must be executable
		t.Fatal(err)
	}
	return name
}

// TestProbeRelease checks the run of the new binary's version that comes
// before any replace (ADR 0047): it must run, name a version, stay within
// its output cap, and get no environment.
func TestProbeRelease(t *testing.T) {
	tests := []struct {
		mode    string
		want    string
		wantErr bool
	}{
		{"ok", "v9.9.9", false},
		{"env", "env-" + probeEnv(), false},
		{"garbage", "", true},
		{"flood", "", true},
		{"fails", "", true},
	}
	dir := t.TempDir()
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			got, err := ProbeRelease(context.Background(), fakeRelease(t, dir, tt.mode))
			if tt.wantErr {
				if !errors.Is(err, ErrProbe) {
					t.Fatalf("ProbeRelease = %q, %v; want ErrProbe", got, err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("ProbeRelease = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
	if _, err := ProbeRelease(context.Background(), filepath.Join(dir, "missing")); !errors.Is(err, ErrProbe) {
		t.Fatalf("missing binary: %v", err)
	}
}

// TestCheckReleaseTarget refuses a binary another local user could swap
// between verification and replace (threat model U3): a link, a file or
// directory open to writes by group or others, an ancestor open to
// writes by others. Another user's file cannot be made without root, so
// ownership is covered by the shared ownedBySelf (egress tests).
func TestCheckReleaseTarget(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, home string) string
		unix  bool // modes only mean something outside Windows
	}{
		{"binary in a private directory", nil, false},
		{"binary writable by group", func(t *testing.T, home string) string {
			exe := installed(t, home)
			chmodTarget(t, exe, 0o775)
			return exe
		}, true},
		{"directory writable by others", func(t *testing.T, home string) string {
			exe := installed(t, home)
			chmodTarget(t, filepath.Dir(exe), 0o777)
			return exe
		}, true},
		{"ancestor writable by others", func(t *testing.T, home string) string {
			exe := installed(t, home)
			chmodTarget(t, filepath.Dir(filepath.Dir(exe)), 0o777)
			return exe
		}, true},
		{"binary is a link", func(t *testing.T, home string) string {
			exe := installed(t, home)
			link := filepath.Join(filepath.Dir(exe), "creep-link")
			if err := os.Symlink(exe, link); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			return link
		}, false},
		{"binary is a directory", func(t *testing.T, home string) string {
			exe := installed(t, home)
			if err := os.Remove(exe); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(exe, 0o700); err != nil {
				t.Fatal(err)
			}
			return exe
		}, false},
		{"relative path", func(*testing.T, string) string { return filepath.Join("bin", "creep") }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.unix && runtime.GOOS == "windows" {
				t.Skip("Windows modes do not express ACLs")
			}
			home := t.TempDir()
			restore := userHomeDir
			userHomeDir = func() (string, error) { return home, nil }
			t.Cleanup(func() { userHomeDir = restore })
			if tt.setup == nil {
				if err := CheckReleaseTarget(installed(t, home)); err != nil {
					t.Fatalf("CheckReleaseTarget: %v", err)
				}
				return
			}
			err := CheckReleaseTarget(tt.setup(t, home))
			if err == nil {
				t.Fatal("CheckReleaseTarget accepted an unsafe target")
			}
			if !errors.Is(err, ErrUnsafeTarget) && !strings.Contains(err.Error(), "update target") {
				t.Fatalf("CheckReleaseTarget = %v", err)
			}
		})
	}
}

func installed(t *testing.T, home string) string {
	t.Helper()
	dir := filepath.Join(home, "tools", "bin")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "creep")
	if err := os.WriteFile(exe, []byte("binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	return exe
}

func chmodTarget(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o700) }) //nolint:gosec // G302: restores a test directory so TempDir cleanup can remove it
}
