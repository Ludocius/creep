package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func modPkg(path, modDir, dir string) linkedPackage {
	p := linkedPackage{ImportPath: path, Dir: dir}
	p.Module = &struct {
		Path string
		Main bool
		Dir  string
	}{Path: path, Dir: modDir}
	return p
}

func TestIsLicenseName(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"LICENSE", true},
		{"license.txt", true},
		{"LICENCE.md", true}, //nolint:misspell // the British spelling is a licence file name too
		{"COPYING", true},
		{"NOTICE", true},
		{"PATENTS", true},
		{"LICENSE-MIT", true},
		{"LICENSE-APACHE-2.0.txt", true},
		{"MIT-LICENSE.txt", true},
		{"LICENSE.docs", true},
		// Source and other files that only start like a license stay out.
		{"license.go", false},
		{"license_test.go", false},
		{"LICENSE-foo.go", false},
		{"licenses.json", false},
		{"NOTICES.yaml", false},
		{"README.md", false},
		{"MY-LICENSE", false},
	}
	for _, tt := range tests {
		if got := isLicenseName(tt.name); got != tt.want {
			t.Errorf("isLicenseName(%q) = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// Protection (#639): the notices can never drop a linked component quietly.
// A module without a license, a package outside its module, a module missing
// from the cache, a package without a module, a license that is not a regular
// file, an empty or oversized license all fail; creep's own packages and
// non-license files stay out; nested licenses above a linked package count.
func TestNoticesNeverDropAModule(t *testing.T) {
	dir := t.TempDir()
	goroot := filepath.Join(dir, "goroot")
	writeFile(t, filepath.Join(goroot, "LICENSE"), "Go license\r\nline two\r\n\r\n")
	writeFile(t, filepath.Join(goroot, "src", "vendor", "x", "net", "LICENSE"), "net license\n")
	writeFile(t, filepath.Join(goroot, "src", "vendor", "x", "net", "http", "a.go"), "package http\n")
	writeFile(t, filepath.Join(goroot, "src", "crypto", "license.go"), "package crypto\n")
	mod := filepath.Join(dir, "mod")
	writeFile(t, filepath.Join(mod, "LICENSE"), "mod license\n")
	writeFile(t, filepath.Join(mod, "NOTICE"), "mod notice\n")
	writeFile(t, filepath.Join(mod, "sub", "a.go"), "package sub\n")
	bare := filepath.Join(dir, "bare")
	writeFile(t, filepath.Join(bare, "a.go"), "package bare\n")
	dirLicense := filepath.Join(dir, "dirlicense")
	writeFile(t, filepath.Join(dirLicense, "LICENSE", "MIT.txt"), "mit\n")
	noticeOnly := filepath.Join(dir, "noticeonly")
	writeFile(t, filepath.Join(noticeOnly, "NOTICE"), "a notice\n")
	writeFile(t, filepath.Join(noticeOnly, "PATENTS"), "patents\n")
	empty := filepath.Join(dir, "empty")
	writeFile(t, filepath.Join(empty, "LICENSE"), "\n \n")
	huge := filepath.Join(dir, "huge")
	writeFile(t, filepath.Join(huge, "LICENSE"), strings.Repeat("x", maxLicenseBytes+1))
	creepDir := filepath.Join(dir, "main")
	writeFile(t, filepath.Join(creepDir, "LICENSE"), "creep license\n")

	std := func(path, d string) linkedPackage {
		return linkedPackage{ImportPath: path, Dir: d, Root: goroot, Standard: true}
	}
	mainPkg := modPkg("creep", creepDir, creepDir)
	mainPkg.Module.Main = true
	noModule := linkedPackage{ImportPath: "loose", Dir: bare}
	ok := []linkedPackage{
		std("vendor/x/net/http", filepath.Join(goroot, "src", "vendor", "x", "net", "http")),
		std("crypto", filepath.Join(goroot, "src", "crypto")),
		modPkg("example.com/mod", mod, filepath.Join(mod, "sub")),
		mainPkg,
	}
	tests := []struct {
		name string
		pkgs []linkedPackage
		want string // error substring; "" means success
	}{
		{"linked set", ok, ""},
		{"module without license", append(ok, modPkg("example.com/bare", bare, bare)), "example.com/bare has no license file"},
		{"package outside its module", append(ok, modPkg("example.com/mod2", mod, bare)), "is outside"},
		{"module not in the cache", append(ok, modPkg("example.com/gone", "", bare)), "not in the module cache"},
		{"package without a module", append(ok, noModule), "belongs to no module"},
		{"standard package without GOROOT", append(ok, linkedPackage{ImportPath: "fmt", Dir: goroot, Standard: true}), "has no GOROOT"},
		{"package without a directory", append(ok, modPkg("example.com/nodir", mod, "")), "no directory"},
		{"license directory", append(ok, modPkg("example.com/dl", dirLicense, dirLicense)), "not a regular file"},
		{"module with only NOTICE and PATENTS", append(ok, modPkg("example.com/noticeonly", noticeOnly, noticeOnly)), "example.com/noticeonly has no license file"},
		{"empty license", append(ok, modPkg("example.com/empty", empty, empty)), "empty"},
		{"oversized license", append(ok, modPkg("example.com/huge", huge, huge)), "larger than"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files, err := collect(tt.pkgs)
			if tt.want != "" {
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("collect error = %v, want %q", err, tt.want)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := noticeFiles{
				stdComponent: {
					"LICENSE":                  "Go license\nline two\n",
					"src/vendor/x/net/LICENSE": "net license\n",
				},
				"example.com/mod": {"LICENSE": "mod license\n", "NOTICE": "mod notice\n"},
			}
			if len(files) != len(want) {
				t.Fatalf("components = %v, want %v", files, want)
			}
			for name, w := range want {
				if len(files[name]) != len(w) {
					t.Errorf("%s files = %q, want %q", name, files[name], w)
				}
				for path, text := range w {
					if files[name][path] != text {
						t.Errorf("%s %s = %q, want %q", name, path, files[name][path], text)
					}
				}
			}
		})
	}
}

// A license reached through a symbolic link is not read: it could point
// anywhere on the host.
func TestNoticesRefuseLinkedLicense(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "elsewhere")
	writeFile(t, target, "not a license\n")
	mod := filepath.Join(dir, "mod")
	writeFile(t, filepath.Join(mod, "a.go"), "package mod\n")
	if err := os.Symlink(target, filepath.Join(mod, "LICENSE")); err != nil {
		t.Skipf("cannot create a symbolic link here: %v", err)
	}
	_, err := collect([]linkedPackage{modPkg("example.com/mod", mod, mod)})
	if err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Fatalf("collect error = %v, want a refusal", err)
	}
}

func TestDirsUpTo(t *testing.T) {
	root := filepath.Join(t.TempDir(), "m")
	tests := []struct {
		name, dir string
		want      []string
		err       bool
	}{
		{"root itself", root, []string{root}, false},
		{"nested", filepath.Join(root, "a", "b"), []string{filepath.Join(root, "a", "b"), filepath.Join(root, "a"), root}, false},
		{"parent", filepath.Dir(root), nil, true},
		{"sibling with the root as prefix", root + "2", nil, true},
		{"climbs out", filepath.Join(root, "..", "x"), nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := dirsUpTo(root, tt.dir)
			if tt.err != (err != nil) {
				t.Fatalf("dirsUpTo error = %v, want error %v", err, tt.err)
			}
			if strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("dirsUpTo = %q, want %q", got, tt.want)
			}
		})
	}
}
