package selfupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ludocius/creep/internal/gateway/sigstore"
	"github.com/Ludocius/creep/internal/gateway/sigstore/sigstoretest"
)

// TestRun drives creep update against a fake release signed by a forged
// Sigstore: it replaces the binary only when every check of ADR 0047
// passes, and otherwise fails closed with the old binary untouched, no
// backup and no temporary file left (threat model U1 to U3).
func TestRun(t *testing.T) {
	f := sigstoretest.New(t)
	root, err := sigstore.ParseTrustedRoot(f.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	other := sigstoretest.New(t)
	otherRoot, err := sigstore.ParseTrustedRoot(other.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		goos     string
		current  string
		untagged bool // --from-untagged
		rel      release
		edit     func(r *fakeRelease)
		root     *sigstore.TrustedRoot
		target   error
		want     error // nil: replaced
		upToDate bool
	}{
		{name: "updates a tar.gz release", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0"}},
		{name: "updates a zip release", goos: "windows", current: "v1.1.0", rel: release{tag: "v1.2.0"}},
		{name: "updates a release candidate", goos: "linux", current: "v1.2.0-rc.1", rel: release{tag: "v1.2.0"}},
		{name: "same version", goos: "linux", current: "v1.2.0", rel: release{tag: "v1.2.0"}, upToDate: true},
		{name: "downgrade", goos: "linux", current: "v1.3.0", rel: release{tag: "v1.2.0"}, want: ErrDowngrade},
		{name: "untagged build", goos: "linux", current: "v1.1.0-3-gabc1234", rel: release{tag: "v1.2.0"}, want: ErrUntagged},
		{name: "dirty build", goos: "linux", current: "dev", rel: release{tag: "v1.2.0"}, want: ErrUntagged},
		{name: "untagged build with --from-untagged", goos: "linux", current: "dev", untagged: true, rel: release{tag: "v1.2.0"}},
		{name: "non-owned or shared directory", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0"}, target: errors.New("owned by another user"), want: ErrUnsafeTarget},
		{name: "tampered archive", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0"}, edit: func(r *fakeRelease) {
			r.files[downloadURL+"v1.2.0/"+assetName("v1.2.0", "linux", "amd64")][20] ^= 1
		}, want: ErrRelease},
		{name: "tampered checksums", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0"}, edit: func(r *fakeRelease) {
			r.files[downloadURL+"v1.2.0/checksums.txt"][0] ^= 1
		}, want: ErrVerify},
		{name: "wrong signer identity", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0", signer: "https://github.com/evil/creep/.github/workflows/release.yml@refs/tags/v1.2.0"}, want: ErrVerify},
		{name: "signed outside any environment", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0", noEnvironment: true}, want: ErrVerify},
		{name: "signed in another environment", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0", environment: "release-tag"}, want: ErrVerify},
		{name: "malformed environment", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0", rawEnvironment: []byte("release")}, want: ErrVerify},
		{name: "signed as another tag (replay)", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0", signedAs: "v1.0.0"}, want: ErrVerify},
		{name: "signed by an untrusted root", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0"}, root: otherRoot, want: ErrVerify},
		{name: "missing bundle", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0"}, edit: func(r *fakeRelease) {
			delete(r.files, downloadURL+"v1.2.0/checksums.txt.sigstore.json")
		}, want: ErrVerify},
		{name: "truncated download", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0"}, edit: func(r *fakeRelease) {
			name := downloadURL + "v1.2.0/" + assetName("v1.2.0", "linux", "amd64")
			r.files[name] = r.files[name][:40]
		}, want: ErrRelease},
		{name: "missing archive", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0"}, edit: func(r *fakeRelease) {
			delete(r.files, downloadURL+"v1.2.0/"+assetName("v1.2.0", "linux", "amd64"))
		}, want: errAny},
		{name: "checksums of another version", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0", sums: "0000000000000000000000000000000000000000000000000000000000000000  creep_1.1.0_linux_amd64.tar.gz\n"}, want: ErrRelease},
		{name: "asset not in checksums", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0", sums: "0000000000000000000000000000000000000000000000000000000000000000  creep_1.2.0_darwin_arm64.tar.gz\n"}, want: ErrRelease},
		{name: "prerelease", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0", latest: `{"tag_name":"v1.2.0","prerelease":true}`}, want: ErrRelease},
		{name: "release candidate tag", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0-rc.1"}, want: ErrRelease},
		{name: "tag that is not semver", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0", latest: `{"tag_name":"latest"}`}, want: ErrRelease},
		{name: "archive without the binary", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0", archive: archiveWith(t, false, map[string]string{"bin/creep": newBinary})}, want: ErrRelease},
		{name: "new binary reports another version", goos: "linux", current: "v1.1.0", rel: release{tag: "v1.2.0"}, edit: func(r *fakeRelease) { r.probe = "v1.0.0" }, want: ErrRelease},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.rel.goos = tt.goos
			fake := newFake(t, f, tt.rel)
			if tt.edit != nil {
				tt.edit(fake)
			}
			r := root
			if tt.root != nil {
				r = tt.root
			}
			exe := installedAt(t, tt.goos)
			res, err := Run(context.Background(), fake.deps(r, tt.target), Options{
				Current: tt.current, Exe: exe, FromUntagged: tt.untagged, GOOS: tt.goos, GOARCH: "amd64",
				Getenv: func(string) string { return "" },
			})
			checkOutcome(t, exe, res, err, tt.want, tt.upToDate)
		})
	}
}

// errAny accepts any error.
var errAny = errors.New("any error")

func checkOutcome(t *testing.T, exe string, res Result, err, want error, upToDate bool) {
	t.Helper()
	got, rerr := os.ReadFile(exe)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if want == nil && !upToDate {
		// Run resolves the path: a Windows runner's TEMP is an 8.3 short name.
		real, rerr := filepath.EvalSymlinks(exe)
		if err != nil || rerr != nil || string(got) != newBinary || res.Backup != real+".bak" {
			t.Fatalf("Run = %+v, %v; binary %q", res, err, got)
		}
		if bak, _ := os.ReadFile(res.Backup); string(bak) != oldBinary {
			t.Fatalf("backup holds %q", bak)
		}
		checkNoLeftovers(t, exe, 2)
		return
	}
	switch {
	case upToDate && (err != nil || !res.UpToDate):
		t.Fatalf("Run = %+v, %v; want up to date", res, err)
	case want == errAny && err == nil, want != nil && want != errAny && !errors.Is(err, want):
		t.Fatalf("Run = %v, want %v", err, want)
	}
	if string(got) != oldBinary {
		t.Fatalf("binary replaced with %q after %v", got, err)
	}
	checkNoLeftovers(t, exe, 1)
}

// checkNoLeftovers wants only the binary (and its backup) in its directory.
func checkNoLeftovers(t *testing.T, exe string, n int) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(exe))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != n {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("directory holds %v, want %d entries", names, n)
	}
}

// TestRunRedirectsPackageManagers never touches a binary a package manager
// installed, found on its real path even behind a link (ADR 0047).
func TestRunRedirectsPackageManagers(t *testing.T) {
	tests := []struct {
		name    string
		path    string // under a temp dir
		goInst  bool
		gobin   bool
		records []string // files beside the binary
		manager string
	}{
		{"Homebrew cask", "homebrew/Caskroom/creep/1.1.0/creep", false, false, nil, "Homebrew"},
		{"Homebrew cellar", "Cellar/creep/1.1.0/bin/creep", false, false, nil, "Homebrew"},
		{"Scoop", "scoop/apps/creep/1.1.0/creep.exe", false, false, nil, "Scoop"},
		{"Scoop under a moved root", "pkgs/apps/creep/1.1.0/creep.exe", false, false, nil, "Scoop"},
		{"Scoop current under a moved root", "pkgs/apps/creep/current/creep.exe", false, false, nil, "Scoop"},
		{"Scoop records beside the binary", "tools/creep-1.1.0/creep.exe", false, false, []string{"manifest.json", "install.json"}, "Scoop"},
		{"only one Scoop record", "tools/creep-1.1.0/creep.exe", false, false, []string{"manifest.json"}, ""},
		{"go install from the proxy", "tools/creep", true, false, nil, "go install"},
		{"in GOBIN", "gobin/creep", false, true, nil, "go install"},
		{"release archive", "tools/creep", false, false, nil, ""},
		{"hand-placed under an apps folder", "home/apps/creep/bin/creep", false, false, nil, ""},
		{"Scoop version with a v prefix", "pkgs/apps/creep/v1.1.0/creep.exe", false, false, nil, "Scoop"},
		{"apps folder of another tool", "pkgs/apps/creep/1.1.0/bin/other", false, false, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := t.TempDir()
			real := filepath.Join(base, filepath.FromSlash(tt.path))
			for _, name := range tt.records {
				if err := os.MkdirAll(filepath.Dir(real), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(filepath.Dir(real), name), []byte("{}"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			gobin := ""
			if tt.gobin {
				gobin = filepath.Dir(real)
			}
			m := managedBy(real, tt.goInst, []string{gobin})
			if tt.manager == "" {
				if m != nil {
					t.Fatalf("managedBy = %v, want none", m)
				}
				return
			}
			if m == nil || m.Manager != tt.manager {
				t.Fatalf("managedBy = %v, want %s", m, tt.manager)
			}
		})
	}
	t.Run("behind a link", func(t *testing.T) {
		base := t.TempDir()
		real := filepath.Join(base, "Caskroom", "creep", "1.1.0", "creep")
		if err := os.MkdirAll(filepath.Dir(real), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(real, []byte(oldBinary), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(base, "creep")
		if err := os.Symlink(real, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		fake := &fakeRelease{files: map[string][]byte{}}
		_, err := Run(context.Background(), fake.deps(nil, nil), Options{Current: "v1.1.0", Exe: link, Getenv: func(string) string { return "" }})
		var m *ManagedError
		if !errors.As(err, &m) || m.Manager != "Homebrew" || len(fake.fetched) != 0 {
			t.Fatalf("Run = %v after %d fetches, want Homebrew before any fetch", err, len(fake.fetched))
		}
	})
}

// TestGoBins finds where go install writes.
func TestGoBins(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	home := filepath.Join("h", "me")
	tests := []struct {
		name string
		env  map[string]string
		want []string
	}{
		{"GOBIN wins", map[string]string{"GOBIN": "gb", "GOPATH": "gp"}, []string{"gb"}},
		{"each GOPATH", map[string]string{"GOPATH": "a" + string(filepath.ListSeparator) + "b"}, []string{filepath.Join("a", "bin"), filepath.Join("b", "bin")}},
		{"default", nil, []string{filepath.Join(home, "go", "bin")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := goBins(env(tt.env), home)
			if len(got) != len(tt.want) {
				t.Fatalf("goBins = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Fatalf("goBins = %v, want %v", got, tt.want)
				}
			}
		})
	}
}
