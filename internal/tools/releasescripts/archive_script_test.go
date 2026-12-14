package releasescripts

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const archiveScript = "../../../.github/scripts/archive-files.sh"

// noGH is the fake gh for a script that must never call it.
const noGH = "#!/bin/sh\necho \"gh $*\" >> \"$GH_LOG\"\nexit 1\n"

// rootFiles are the members goreleaser writes into each archive today.
var rootFiles = []string{"creep", "LICENSE", "NOTICE", "THIRD_PARTY_NOTICES", "README.md"}

func tarGz(t *testing.T, members []string) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range members {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: 1}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func zipFile(t *testing.T, members []string) string {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range members {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// without returns rootFiles with drop replaced by repl, or removed if repl is "".
func without(drop, repl string) []string {
	var out []string
	for _, name := range rootFiles {
		switch {
		case name != drop:
			out = append(out, name)
		case repl != "":
			out = append(out, repl)
		}
	}
	return out
}

// Protection (#636, #638 A4): release.yml's dry-run lists every archive
// goreleaser built and fails unless NOTICE, THIRD_PARTY_NOTICES (#639) and
// LICENSE sit at its root, so
// an archive that drops either, nests it in a folder, renames it or cannot
// be read, and a dist/ with no archive, all fail.
func TestArchiveFilesScript(t *testing.T) {
	if _, err := exec.LookPath("unzip"); err != nil {
		t.Skip("unzip not installed; the release runner has it")
	}
	tests := []struct {
		name     string
		tar, zip []string
		corrupt  bool
		empty    bool
		want     string
	}{
		{name: "goreleaser layout", tar: rootFiles, zip: rootFiles, want: "every archive holds NOTICE THIRD_PARTY_NOTICES LICENSE"},
		{name: "tar without NOTICE", tar: without("NOTICE", ""), zip: rootFiles, want: "linux_amd64.tar.gz has no NOTICE"},
		{name: "zip without LICENSE", tar: rootFiles, zip: without("LICENSE", ""), want: "windows_amd64.zip has no LICENSE"},
		{name: "zip without THIRD_PARTY_NOTICES", tar: rootFiles, zip: without("THIRD_PARTY_NOTICES", ""), want: "windows_amd64.zip has no THIRD_PARTY_NOTICES"},
		{name: "THIRD_PARTY_NOTICES renamed", tar: without("THIRD_PARTY_NOTICES", "THIRD_PARTY_NOTICES.txt"), zip: rootFiles, want: "linux_amd64.tar.gz has no THIRD_PARTY_NOTICES"},
		{name: "NOTICE in a folder", tar: without("NOTICE", "creep_1/NOTICE"), zip: rootFiles, want: "has no NOTICE"},
		{name: "NOTICE renamed", tar: rootFiles, zip: without("NOTICE", "NOTICE.txt"), want: "has no NOTICE"},
		{name: "unreadable archive", tar: rootFiles, zip: rootFiles, corrupt: true, want: "cannot list"},
		{name: "no archive", empty: true, want: "no release archive"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dist := t.TempDir()
			if !tt.empty {
				tarData := tarGz(t, tt.tar)
				if tt.corrupt {
					tarData = "not a gzip stream"
				}
				mustWrite(t, filepath.Join(dist, "creep_1_linux_amd64.tar.gz"), tarData)
				mustWrite(t, filepath.Join(dist, "creep_1_windows_amd64.zip"), zipFile(t, tt.zip))
			}
			r := runBash(t, archiveScript, noGH, "", nil, dist)
			wantCode := 1
			if tt.name == "goreleaser layout" {
				wantCode = 0
			}
			if r.code != wantCode || !strings.Contains(r.out, tt.want) || r.calls != "" {
				t.Fatalf("exit %d, want %d with %q, gh calls %q:\n%s", r.code, wantCode, tt.want, r.calls, r.out)
			}
		})
	}
}

// The dry-run must run the archive check on goreleaser's output and hash the
// archives, not only the binaries, across its two builds (#638 A2, A4).
func TestReleaseDryRunChecksArchives(t *testing.T) {
	workflow := readRepo(t, ".github/workflows/release.yml")
	snapshot := strings.Index(workflow, "goreleaser release --snapshot --clean --skip=sign,publish\n")
	for _, want := range []string{
		"        run: bash .github/scripts/archive-files.sh dist\n",
		"          sha256sum dist/creep_*/creep* dist/*.tar.gz dist/*.zip > \"$RUNNER_TEMP/first.sha256\"\n",
		"          sha256sum dist/creep_*/creep* dist/*.tar.gz dist/*.zip | diff \"$RUNNER_TEMP/first.sha256\" -\n",
		"      - .github/scripts/archive-files.sh\n",
	} {
		at := strings.Index(workflow, want)
		if at < 0 || at < snapshot && !strings.HasPrefix(want, "      - ") {
			t.Errorf("release.yml lacks %q after the snapshot build", want)
		}
	}
	if snapshot < 0 {
		t.Error("release.yml has no snapshot build")
	}
}
