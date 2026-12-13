package gateway

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// fakeInfo is the fs.FileInfo a fake lstat returns.
type fakeInfo struct{ mode fs.FileMode }

func (f fakeInfo) Name() string       { return "fake" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

// noNetworkStat wraps a stat-like call and fails the test when it is
// given a device or UNC path: on Windows that call alone would open an
// SMB session to the host, so the call is not made.
func noNetworkStat[T any](t *testing.T, call func(string) (T, error)) func(string) (T, error) {
	t.Helper()
	return func(p string) (T, error) {
		if isDeviceOrUNC(p) {
			t.Errorf("stat of device or network path %q", p)
			var zero T
			return zero, fs.ErrNotExist
		}
		return call(p)
	}
}

// Security (#487): a device or UNC PATH entry is skipped before anything
// in it is stat'ed, and the program comes from the next entry, or is
// not found.
func TestResolveProgramSkipsNetworkPathEntries(t *testing.T) {
	bin, repo := t.TempDir(), t.TempDir()
	cli := filepath.Join(bin, "creep-unc-cli.exe")
	if err := os.WriteFile(cli, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, path, program string
		found               bool
	}{
		{"UNC entry first", `\\creep-test-host\share;` + bin, "creep-unc-cli", true},
		{"verbatim UNC entry", `\\?\UNC\creep-test-host\share;` + bin, "creep-unc-cli", true},
		{"forward-slash UNC entry", `//creep-test-host/share;` + bin, "creep-unc-cli", true},
		{"quoted UNC entry", `"\\creep-test-host\share";` + bin, "creep-unc-cli", true},
		{"device entry", `\\.\pipe\creep;` + bin, "creep-unc-cli", true},
		{"backslash root entry joins to a UNC host", `\;` + bin, "creep-unc-cli", true},
		{"slash root entry joins to a UNC host", `/;` + bin, "creep-unc-cli", true},
		{"GLOBALROOT Mup entry", `\\?\GLOBALROOT\Device\Mup\creep-test-host\share;` + bin, "creep-unc-cli", true},
		{"NT GLOBALROOT Mup entry", `\??\GLOBALROOT\Device\Mup\creep-test-host\share;` + bin, "creep-unc-cli", true},
		{"verbatim pipe entry", `\\?\pipe\creep;` + bin, "creep-unc-cli", true},
		{"verbatim drive entry", `\\?\` + bin, "creep-unc-cli", true},
		{"only UNC entries", `\\creep-test-host\share;\\?\UNC\creep-second-host\share`, "creep-unc-cli", false},
		{"UNC program", bin, `\\creep-test-host\share\creep-unc-cli.exe`, false},
		{"verbatim UNC program", bin, `\\?\UNC\creep-test-host\share\creep-unc-cli.exe`, false},
		{"GLOBALROOT Mup program", bin, `\\?\GLOBALROOT\Device\Mup\creep-test-host\share\creep-unc-cli.exe`, false},
		{"verbatim drive program", repo, `\\?\` + cli, true},
		{"drive-relative name", bin, `C:creep-unc-cli.exe`, false},
		{"stream name", bin, `creep-unc-cli.exe:creep`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pfs := programFS{
				path:     tt.path,
				find:     noNetworkStat(t, exec.LookPath),
				lstat:    noNetworkStat(t, os.Lstat),
				readlink: noNetworkStat(t, os.Readlink),
			}
			got, err := pfs.resolveProgram(tt.program, repo)
			if !tt.found {
				if !errors.Is(err, ErrCommand) {
					t.Fatalf("resolveProgram = %q, %v; want ErrCommand", got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveProgram: %v", err)
			}
			if !sameStatFile(t, got, cli) {
				t.Errorf("resolveProgram = %q, want %q", got, cli)
			}
		})
	}
}

// Security (#487): a link or junction whose target is a device or UNC
// path is refused before the target is stat'ed, at any hop; a local
// target is still followed.
func TestFinalPathRefusesNetworkLinkTargets(t *testing.T) {
	const link, hop = `C:\creep-fake\link`, `C:\creep-fake\hop`
	tests := []struct {
		name, target, hopTarget, want string
	}{
		{"UNC target", `\\creep-test-host\share\bin`, "", ""},
		{"NT UNC target", `\??\UNC\creep-test-host\share\bin`, "", ""},
		{"verbatim UNC target", `\\?\UNC\creep-test-host\share\bin`, "", ""},
		{"forward-slash UNC target", `//creep-test-host/share/bin`, "", ""},
		{"device target", `\\.\C:\bin`, "", ""},
		{"GLOBALROOT Mup target", `\\?\GLOBALROOT\Device\Mup\creep-test-host\share\bin`, "", ""},
		{"NT GLOBALROOT Mup target", `\??\GLOBALROOT\Device\Mup\creep-test-host\share\bin`, "", ""},
		{"verbatim pipe target", `\\?\pipe\creep`, "", ""},
		{"UNC at the second hop", hop, `\\creep-test-host\share\bin`, ""},
		{"local target", `C:\creep-fake\real`, "", `C:\creep-fake\real\cli.exe`},
		{"verbatim drive target", `\\?\C:\creep-fake\real`, "", `C:\creep-fake\real\cli.exe`},
		{"NT drive target", `\??\C:\creep-fake\real`, "", `C:\creep-fake\real\cli.exe`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			targets := map[string]string{link: tt.target, hop: tt.hopTarget}
			pfs := programFS{
				lstat: noNetworkStat(t, func(p string) (fs.FileInfo, error) {
					if p == link || p == hop {
						return fakeInfo{fs.ModeSymlink}, nil
					}
					return fakeInfo{}, nil
				}),
				readlink: noNetworkStat(t, func(p string) (string, error) { return targets[p], nil }),
			}
			got, err := pfs.finalPath(link + `\cli.exe`)
			if tt.want != "" {
				if err != nil || got != tt.want {
					t.Fatalf("finalPath = %q, %v; want %q", got, err, tt.want)
				}
				return
			}
			if !errors.Is(err, errNetworkPath) {
				t.Fatalf("finalPath = %q, %v; want errNetworkPath", got, err)
			}
		})
	}
}

func sameStatFile(t *testing.T, a, b string) bool {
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
