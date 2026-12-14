package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const release = "builds:\n  - env:\n      - CGO_ENABLED=0\n    goos: [linux, windows]\n    goarch: [amd64]\n"

func TestReleaseTargets(t *testing.T) {
	tests := []struct {
		name, config string
		want         []target
		err          string
	}{
		{"one build", release, []target{{"linux", "amd64"}, {"windows", "amd64"}}, ""},
		{"no goarch", "goos: [linux]\n", nil, "found 1 and 0"},
		{"two builds", release + "  - goos: [darwin]\n    goarch: [arm64]\n", nil, "found 2 and 2"},
		{"empty value", "goos: [linux, ]\ngoarch: [amd64]\n", nil, "not a plain name"},
		// Target values reach go list's environment: only plain names pass.
		{"hostile value", "goos: [linux GOFLAGS=-tags=x]\ngoarch: [amd64]\n", nil, "not a plain name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := releaseTargets(tt.config)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("releaseTargets error = %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil || len(got) != len(tt.want) {
				t.Fatalf("releaseTargets = %v, %v, want %v", got, err, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("target %d = %v, want %v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

// The committed release config yields the six release targets.
func TestCommittedReleaseTargets(t *testing.T) {
	config, err := os.ReadFile(filepath.Join("..", "..", "..", ".goreleaser.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	targets, err := releaseTargets(string(config))
	if err != nil || len(targets) != 6 {
		t.Fatalf("releaseTargets = %v, %v; want 6 targets", targets, err)
	}
}

func TestDecodePackages(t *testing.T) {
	pkgs, err := decodePackages([]byte(`{"ImportPath":"a","Standard":true}{"ImportPath":"b","Module":{"Path":"m","Dir":"d"}}`))
	if err != nil || len(pkgs) != 2 || pkgs[1].Module.Dir != "d" {
		t.Fatalf("decodePackages = %+v, %v", pkgs, err)
	}
	if _, err := decodePackages([]byte(`{"ImportPath":`)); err == nil {
		t.Error("truncated go list output decoded without error")
	}
}

// Each text appears once under every file that carries it, the Go
// distribution comes first, and the output does not depend on map order.
func TestRender(t *testing.T) {
	files := noticeFiles{
		"b.example/mod":  {"LICENSE": "BSD\n", "NOTICE": "b notice\n"},
		"a.example/mod":  {"LICENSE": "MIT a\n"},
		stdComponent:     {"LICENSE": "BSD\n", "PATENTS": "patents\n"},
		"c.example/same": {"LICENSE": "BSD\n"},
	}
	got := string(render(files))
	for range 20 {
		if again := string(render(files)); again != got {
			t.Fatal("render is not deterministic")
		}
	}
	list := "  " + stdComponent + "\n  a.example/mod\n  b.example/mod\n  c.example/same\n"
	if !strings.Contains(got, "Components:\n"+list) {
		t.Errorf("component list missing or out of order:\n%s", got)
	}
	bsd := bigRule + "\n" + stdComponent + ": LICENSE\nb.example/mod: LICENSE\nc.example/same: LICENSE\n" + smallRule + "\n\nBSD\n"
	if strings.Count(got, "BSD\n") != 1 || !strings.Contains(got, bsd) {
		t.Errorf("shared text not rendered once under its carriers:\n%s", got)
	}
	order := []string{stdComponent + ": LICENSE", stdComponent + ": PATENTS", "a.example/mod: LICENSE", "b.example/mod: NOTICE"}
	last := -1
	for _, carrier := range order {
		at := strings.Index(got, carrier+"\n")
		if at <= last {
			t.Errorf("%q out of order:\n%s", carrier, got)
		}
		last = at
	}
}

// fakeRoot writes a module root with a release config and one module license.
func fakeRoot(t *testing.T) (string, lister) {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".goreleaser.yaml"), release)
	mod := filepath.Join(root, "cache", "mod")
	writeFile(t, filepath.Join(mod, "LICENSE"), "mod license\n")
	list := func(string, []target) ([]linkedPackage, error) {
		return []linkedPackage{modPkg("example.com/mod", mod, mod)}, nil
	}
	return root, list
}

// The drift check (#639): -check fails when the committed file differs from
// what the linked set gives, a CRLF checkout is not drift, and a listing or
// config failure is an error, never a pass.
func TestNoticesDriftFails(t *testing.T) {
	failing := func(string, []target) ([]linkedPackage, error) { return nil, errors.New("go list failed") }
	tests := []struct {
		name    string
		prepare func(t *testing.T, root string, list lister) lister
		check   bool
		want    int
		out     string
	}{
		{"write", nil, false, 0, "wrote THIRD_PARTY_NOTICES"},
		{"check fresh", writeFresh(""), true, 0, "ok"},
		{"check CRLF checkout", writeFresh("crlf"), true, 0, "ok"},
		{"check missing file", nil, true, 1, "is stale"},
		{"check edited file", writeFresh("edit"), true, 1, "is stale"},
		{"check new module", func(t *testing.T, root string, list lister) lister {
			writeFresh("")(t, root, list)
			extra := filepath.Join(root, "cache", "extra")
			writeFile(t, filepath.Join(extra, "LICENSE"), "extra license\n")
			return func(r string, ts []target) ([]linkedPackage, error) {
				pkgs, err := list(r, ts)
				return append(pkgs, modPkg("example.com/extra", extra, extra)), err
			}
		}, true, 1, "is stale"},
		{"listing fails", func(*testing.T, string, lister) lister { return failing }, true, 2, "go list failed"},
		{"no release config", func(t *testing.T, root string, list lister) lister {
			if err := os.Remove(filepath.Join(root, ".goreleaser.yaml")); err != nil {
				t.Fatal(err)
			}
			return list
		}, false, 2, "read release targets"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root, list := fakeRoot(t)
			if tt.prepare != nil {
				list = tt.prepare(t, root, list)
			}
			var out bytes.Buffer
			cfg := config{root: root, out: "THIRD_PARTY_NOTICES", release: ".goreleaser.yaml", check: tt.check}
			if got := run(cfg, list, &out); got != tt.want || !strings.Contains(out.String(), tt.out) {
				t.Fatalf("run = %d %q, want %d %q", got, out.String(), tt.want, tt.out)
			}
		})
	}
}

// writeFresh writes the file run would write, then alters it by how.
func writeFresh(how string) func(t *testing.T, root string, list lister) lister {
	return func(t *testing.T, root string, list lister) lister {
		t.Helper()
		var out bytes.Buffer
		if code := run(config{root: root, out: "THIRD_PARTY_NOTICES", release: ".goreleaser.yaml"}, list, &out); code != 0 {
			t.Fatalf("write: %s", out.String())
		}
		path := filepath.Join(root, "THIRD_PARTY_NOTICES")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		switch how {
		case "crlf":
			data = bytes.ReplaceAll(data, []byte("\n"), []byte("\r\n"))
		case "edit":
			data = bytes.Replace(data, []byte("mod license"), []byte("mod license, edited"), 1)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil { //nolint:gosec // G703: path is under t.TempDir()
			t.Fatal(err)
		}
		return list
	}
}
