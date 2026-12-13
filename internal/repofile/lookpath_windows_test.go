//go:build windows

package repofile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeInfo is the fs.FileInfo a fake Lstat or Stat returns.
type fakeInfo struct{ mode fs.FileMode }

func (f fakeInfo) Name() string       { return "fake" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

// noNetworkStat wraps a stat-like call and fails the test when it is given
// a device or UNC path: on Windows that call alone would open an SMB
// session to the host, so the call is not made. It spells the rule
// itself, so a regression in isDeviceOrUNC cannot hide its own stats.
func noNetworkStat[T any](t *testing.T, call func(string) (T, error)) func(string) (T, error) {
	t.Helper()
	return func(p string) (T, error) {
		if networkSpelling(p) {
			t.Errorf("stat of device or network path %q", p)
			var zero T
			return zero, fs.ErrNotExist
		}
		return call(p)
	}
}

// networkSpelling is the test's own device or UNC rule: two leading
// separators, or a verbatim prefix not followed by a drive letter.
func networkSpelling(p string) bool {
	for _, prefix := range []string{`\\?\`, `\??\`, `//?/`} {
		if len(p) >= len(prefix) && strings.EqualFold(p[:len(prefix)], prefix) {
			rest := p[len(prefix):]
			return len(rest) < 2 || rest[1] != ':'
		}
	}
	return len(p) >= 2 && strings.ContainsRune(`\/`, rune(p[0])) && strings.ContainsRune(`\/`, rune(p[1]))
}

func guardedOSPathFS(t *testing.T) PathFS {
	return PathFS{
		Stat:     noNetworkStat(t, os.Stat),
		Lstat:    noNetworkStat(t, os.Lstat),
		Readlink: noNetworkStat(t, os.Readlink),
	}
}

// Security (#527): a device or UNC PATH entry is skipped before anything
// in it is stat'ed, and the scanner comes from the next entry, or is
// missing.
func TestDetectScannersSkipsNetworkPathEntries(t *testing.T) {
	bin, repo := t.TempDir(), t.TempDir()
	fakeBinary(t, bin, "gitleaks", 0o755)
	tests := []struct {
		name, path string
		want       ScannerState
	}{
		{"UNC entry first", `\\creep-test-host\share;` + bin, ScannerFound},
		{"verbatim UNC entry", `\\?\UNC\creep-test-host\share;` + bin, ScannerFound},
		{"forward-slash UNC entry", `//creep-test-host/share;` + bin, ScannerFound},
		{"quoted UNC entry", `"\\creep-test-host\share";` + bin, ScannerFound},
		{"device entry", `\\.\pipe\creep;` + bin, ScannerFound},
		{"backslash root entry joins to a UNC host", `\;` + bin, ScannerFound},
		{"slash root entry joins to a UNC host", `/;` + bin, ScannerFound},
		{"GLOBALROOT Mup entry", `\\?\GLOBALROOT\Device\Mup\creep-test-host\share;` + bin, ScannerFound},
		{"NT GLOBALROOT Mup entry", `\??\GLOBALROOT\Device\Mup\creep-test-host\share;` + bin, ScannerFound},
		{"verbatim pipe entry", `\\?\pipe\creep;` + bin, ScannerFound},
		{"verbatim drive entry", `\\?\` + bin, ScannerFound},
		{"only UNC entries", `\\creep-test-host\share;\\?\UNC\creep-second-host\share`, ScannerMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := guardedOSPathFS(t).detectScanners([]string{"gitleaks"}, ScannerEnv{Path: tt.path, Repo: repo})
			if got[0].State != tt.want {
				t.Fatalf("state = %d, want %d", got[0].State, tt.want)
			}
			if tt.want == ScannerFound && !sameFile(t, got[0].Path, filepath.Join(bin, "gitleaks.exe")) {
				t.Errorf("path = %q, want the binary in %q", got[0].Path, bin)
			}
		})
	}
}

// Security (#527): a PATH entry, or the program file itself, that is a
// link or junction to a device or UNC path is refused before the target
// is stat'ed, at any hop; the program then comes from the next entry, or
// is not found. A local target is still followed.
func TestLookPathRefusesNetworkLinkTargets(t *testing.T) {
	const (
		root  = `C:\creep-fake`
		link  = root + `\link` // a PATH entry that is a junction
		hop   = root + `\hop`
		bin   = root + `\bin`
		local = root + `\local`
	)
	tests := []struct {
		name, path, target, hopTarget, want string
		err                                 error
	}{
		{"UNC target", link + ";" + bin, `\\creep-test-host\share\bin`, "", bin + `\creep-cli.exe`, nil},
		{"NT UNC target", link + ";" + bin, `\??\UNC\creep-test-host\share\bin`, "", bin + `\creep-cli.exe`, nil},
		{"verbatim UNC target", link + ";" + bin, `\\?\UNC\creep-test-host\share\bin`, "", bin + `\creep-cli.exe`, nil},
		{"forward-slash UNC target", link + ";" + bin, `//creep-test-host/share/bin`, "", bin + `\creep-cli.exe`, nil},
		{"device target", link + ";" + bin, `\\.\C:\bin`, "", bin + `\creep-cli.exe`, nil},
		{"GLOBALROOT Mup target", link + ";" + bin, `\\?\GLOBALROOT\Device\Mup\creep-test-host\share\bin`, "", bin + `\creep-cli.exe`, nil},
		{"verbatim pipe target", link + ";" + bin, `\\?\pipe\creep`, "", bin + `\creep-cli.exe`, nil},
		{"UNC at the second hop", link + ";" + bin, hop, `\\creep-test-host\share\bin`, bin + `\creep-cli.exe`, nil},
		{"only a link to a share", link, `\\creep-test-host\share\bin`, "", "", ErrNotFound},
		{"local target", link + ";" + bin, local, "", local + `\creep-cli.exe`, nil},
		{"verbatim drive target", link + ";" + bin, `\\?\` + local, "", local + `\creep-cli.exe`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			targets := map[string]string{link: tt.target, hop: tt.hopTarget}
			info := func(p string) (fs.FileInfo, error) {
				switch p {
				case link, hop:
					return fakeInfo{fs.ModeSymlink}, nil
				case root, bin, local:
					return fakeInfo{fs.ModeDir}, nil
				case bin + `\creep-cli.exe`, local + `\creep-cli.exe`:
					return fakeInfo{}, nil
				}
				return nil, fs.ErrNotExist
			}
			pfs := PathFS{
				Stat:     noNetworkStat(t, info),
				Lstat:    noNetworkStat(t, info),
				Readlink: noNetworkStat(t, func(p string) (string, error) { return targets[p], nil }),
			}
			got, err := pfs.LookPath("creep-cli", tt.path, ".EXE")
			if tt.err != nil {
				if !errors.Is(err, tt.err) {
					t.Fatalf("LookPath = %q, %v; want %v", got, err, tt.err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("LookPath = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}

// LookPath reads PATHEXT as exec.LookPath does (#528 review T1): an entry
// without its leading dot still names the extension, case is ignored, and
// an extension not listed is not tried.
func TestLookPathPathExt(t *testing.T) {
	bin := t.TempDir()
	fakeBinary(t, bin, "creep-ext-cli", 0o755)
	tests := []struct {
		pathExt string
		found   bool
	}{
		{"EXE", true},
		{".EXE", true},
		{".exe", true},
		{"COM;EXE", true},
		{";;EXE;", true},
		{"", true}, // the default list holds .EXE
		{".COM;.BAT", false},
		{"COM", false},
	}
	for _, tt := range tests {
		t.Run(tt.pathExt, func(t *testing.T) {
			got, err := guardedOSPathFS(t).LookPath("creep-ext-cli", bin, tt.pathExt)
			if !tt.found {
				if !errors.Is(err, ErrNotFound) {
					t.Fatalf("LookPath = %q, %v; want ErrNotFound", got, err)
				}
				return
			}
			if err != nil || !sameFile(t, got, filepath.Join(bin, "creep-ext-cli.exe")) {
				t.Fatalf("LookPath = %q, %v; want the .exe in %q", got, err, bin)
			}
		})
	}
}

// Security (#527): OutsideRepo refuses a device or UNC program path, or
// one whose directory links to a share, before it is stat'ed: internal/
// scanrun and internal/sandbox check every program and PATH entry with it.
func TestOutsideRepoRefusesNetworkPaths(t *testing.T) {
	repo := t.TempDir()
	for _, p := range []string{
		`\\creep-test-host\share\gitleaks.exe`,
		`\\creep-test-host\share`,
		`\\?\UNC\creep-test-host\share\gitleaks.exe`,
		`//creep-test-host/share/gitleaks.exe`,
		`\\.\pipe\creep`,
		`\\?\GLOBALROOT\Device\Mup\creep-test-host\share\gitleaks.exe`,
	} {
		t.Run(p, func(t *testing.T) {
			if final, ok := guardedOSPathFS(t).OutsideRepo(p, repo); ok {
				t.Errorf("OutsideRepo(%q) = %q, true; want refused", p, final)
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
