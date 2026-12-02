package actionscripts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGH serves `gh release download` from $FAKE_RELEASE, failing like gh
// when a pattern names no asset, and answers `gh attestation verify` with
// $FAKE_ATTEST, logging each call.
const fakeGH = `echo "$*" >>"$FAKE_LOG"
case "$1 $2" in
  "release download")
    [ "${FAKE_DOWNLOAD:-ok}" = ok ] || exit 1
    dir="" pats=""
    while [ $# -gt 0 ]; do
      case "$1" in
        --dir) dir="$2" ;;
        --pattern) pats="$pats $2" ;;
      esac
      shift
    done
    for p in $pats; do cp "$FAKE_RELEASE/$p" "$dir"/ || exit 1; done ;;
  "attestation verify") exit "${FAKE_ATTEST:-0}" ;;
  *) echo "unexpected gh call" >&2; exit 2 ;;
esac
`

func releaseArchive(t *testing.T, member string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("#!/bin/sh\necho fake creep\n")
	if err := tw.WriteHeader(&tar.Header{Name: member, Mode: 0o755, Size: int64(len(body))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func checksumsFile(archive string, data []byte, mode string) string {
	sum := sha256.Sum256(data)
	good := hex.EncodeToString(sum[:])
	other := strings.Repeat("0", 64) + "  creep_0.7.0_linux_amd64.tar.gz.sbom.json\n"
	switch mode {
	case "bad":
		return strings.Repeat("a", 64) + "  " + archive + "\n" + other
	case "missing":
		return other
	case "duplicate":
		return good + "  " + archive + "\n" + good + "  " + archive + "\n"
	}
	return other + good + "  " + archive + "\n"
}

// Protection (ADR 0023): the downloaded archive runs only after its
// SHA-256 matches checksums.txt and its build provenance verifies against
// the release workflow at the same tag on a GitHub-hosted runner, in that
// order; any failure stops before a binary is extracted. The tag comes from
// the version input or a release-tag Action ref, never from a SHA or branch.
func TestInstallVerifiesBeforeUse(t *testing.T) {
	tests := []struct {
		name        string
		version     string
		actionRef   string
		os, arch    string
		checksums   string
		member      string
		env         map[string]string
		wantCode    int
		want        string
		wantAttest  bool
		wantArchive string
	}{
		{"verified release", "v0.7.0", "", "Linux", "X64", "good", "creep", nil, 0, "checksum and build provenance verified", true, "creep_0.7.0_linux_amd64.tar.gz"},
		{"tag from the Action ref", "", "v0.7.0", "macOS", "ARM64", "good", "creep", nil, 0, "verified", true, "creep_0.7.0_darwin_arm64.tar.gz"},
		{"prerelease tag", "v0.7.0-rc.1", "", "Linux", "ARM64", "good", "creep", nil, 0, "verified", true, "creep_0.7.0-rc.1_linux_arm64.tar.gz"},
		{"checksum mismatch", "v0.7.0", "", "Linux", "X64", "bad", "creep", nil, 1, "checksum mismatch", false, "creep_0.7.0_linux_amd64.tar.gz"},
		{"archive not in checksums", "v0.7.0", "", "Linux", "X64", "missing", "creep", nil, 1, "no single SHA-256", false, "creep_0.7.0_linux_amd64.tar.gz"},
		{"archive listed twice", "v0.7.0", "", "Linux", "X64", "duplicate", "creep", nil, 1, "no single SHA-256", false, "creep_0.7.0_linux_amd64.tar.gz"},
		{"provenance fails", "v0.7.0", "", "Linux", "X64", "good", "creep", map[string]string{"FAKE_ATTEST": "1"}, 1, "did not verify", true, "creep_0.7.0_linux_amd64.tar.gz"},
		{"download fails", "v0.7.0", "", "Linux", "X64", "good", "creep", map[string]string{"FAKE_DOWNLOAD": "no"}, 1, "could not download", false, "creep_0.7.0_linux_amd64.tar.gz"},
		{"archive without creep", "v0.7.0", "", "Linux", "X64", "good", "other", nil, 1, "could not extract", true, "creep_0.7.0_linux_amd64.tar.gz"},
		{"Action pinned by SHA", "", strings.Repeat("ab", 20), "Linux", "X64", "good", "creep", nil, 1, "set the version input", false, ""},
		{"Action on a branch", "", "main", "Linux", "X64", "good", "creep", nil, 1, "set the version input", false, ""},
		{"version with shell text", "v0.7.0;id", "", "Linux", "X64", "good", "creep", nil, 1, "set the version input", false, ""},
		{"version glob", "v0.*", "", "Linux", "X64", "good", "creep", nil, 1, "set the version input", false, ""},
		{"Windows runner", "v0.7.0", "", "Windows", "X64", "good", "creep", nil, 1, "Linux and macOS runners only", false, ""},
		{"32-bit runner", "v0.7.0", "", "Linux", "X86", "good", "creep", nil, 1, "X64 and ARM64 runners only", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t)
			s.fake("gh", fakeGH)
			release, log := t.TempDir(), filepath.Join(t.TempDir(), "gh.log")
			mustWrite(t, log, "", 0o600)
			archive := tt.wantArchive
			if archive != "" {
				data := releaseArchive(t, tt.member)
				mustWrite(t, filepath.Join(release, archive), string(data), 0o600)
				mustWrite(t, filepath.Join(release, "checksums.txt"), checksumsFile(archive, data, tt.checksums), 0o600)
			}
			s.env = map[string]string{"FAKE_RELEASE": release, "FAKE_LOG": log, "INPUT_VERSION": tt.version,
				"ACTION_REF": tt.actionRef, "RUNNER_OS": tt.os, "RUNNER_ARCH": tt.arch, "GH_TOKEN": "t"}
			for k, v := range tt.env {
				s.env[k] = v
			}
			r := s.run("install.sh")
			wantCode(t, r, tt.wantCode, tt.want)
			calls := mustRead(t, log)
			checkAttestCall(t, calls, tt.wantAttest, tt.version+tt.actionRef, currentSigner)
			checkInstalled(t, r, tt.wantCode == 0)
		})
	}
}

// signer is the identity install.sh must pass to gh attestation verify, and
// whether the attestation comes from a bundle in the release, not the API.
type signer struct {
	repo   string
	bundle bool
}

var (
	currentSigner = signer{repo: "Ludocius/creep"}
	movedSigner   = signer{repo: "sneakercreepers/creep", bundle: true}
)

func checkAttestCall(t *testing.T, calls string, want bool, tag string, id signer) {
	t.Helper()
	line := attestLine(calls)
	if (line != "") != want {
		t.Fatalf("attestation verify called: %v, want %v\n%s", line != "", want, calls)
	}
	if !want {
		return
	}
	for _, arg := range []string{"--repo " + id.repo + " ", "--signer-workflow " + id.repo + "/.github/workflows/release.yml ",
		"--source-ref refs/tags/" + tag + " ", "--deny-self-hosted-runners"} {
		if !strings.Contains(line, arg) {
			t.Errorf("attestation verify lacks %q:\n%s", arg, line)
		}
	}
	if got := strings.Contains(line, "--bundle "); got != id.bundle {
		t.Errorf("attestation verify reads a bundle: %v, want %v\n%s", got, id.bundle, line)
	}
}

func attestLine(calls string) string {
	for _, line := range strings.Split(calls, "\n") {
		if strings.HasPrefix(line, "attestation verify") {
			return line
		}
	}
	return ""
}

// Protection (G1): a release built before the repository moved verifies
// only against the old signer, with the bundle the Action itself carries,
// and only for the pinned tags; every other tag, near-misses included, needs
// the current identity. A missing or linked bundle stops before gh runs, a
// failing one before extraction, and every asset comes from the current
// repository.
func TestInstallMovedReleases(t *testing.T) {
	tests := []struct {
		name     string
		tag      string
		bundle   string
		attest   string
		wantCode int
		want     string
		id       signer
		verified bool
	}{
		{"release before the move", "v0.1.0", "file", "0", 0, "verified", movedSigner, true},
		{"last release before the move", "v0.6.0", "file", "0", 0, "verified", movedSigner, true},
		{"patch release before the move", "v0.5.1", "file", "0", 0, "verified", movedSigner, true},
		{"bundle missing", "v0.2.0", "none", "0", 1, "carries no attestation bundle", movedSigner, false},
		{"bundle is a link", "v0.4.0", "link", "0", 1, "carries no attestation bundle", movedSigner, false},
		{"bundle does not verify", "v0.3.0", "file", "1", 1, "did not verify", movedSigner, true},
		{"release after the move", "v0.7.0", "none", "0", 0, "verified", currentSigner, true},
		{"prefix of a moved tag", "v0.5.10", "none", "0", 0, "verified", currentSigner, true},
		{"candidate of a moved tag", "v0.6.0-rc.1", "none", "0", 0, "verified", currentSigner, true},
		{"new tag with a bundle", "v0.7.0", "file", "0", 0, "verified", currentSigner, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t)
			s.fake("gh", fakeGH)
			release, log := t.TempDir(), filepath.Join(t.TempDir(), "gh.log")
			mustWrite(t, log, "", 0o600)
			archive := "creep_" + strings.TrimPrefix(tt.tag, "v") + "_linux_amd64.tar.gz"
			data := releaseArchive(t, "creep")
			mustWrite(t, filepath.Join(release, archive), string(data), 0o600)
			mustWrite(t, filepath.Join(release, "checksums.txt"), checksumsFile(archive, data, "good"), 0o600)
			s.root = actionTree(t, tt.tag, tt.bundle)
			s.env = map[string]string{"FAKE_RELEASE": release, "FAKE_LOG": log, "FAKE_ATTEST": tt.attest,
				"INPUT_VERSION": tt.tag, "RUNNER_OS": "Linux", "RUNNER_ARCH": "X64", "GH_TOKEN": "t"}
			r := s.run("install.sh")
			wantCode(t, r, tt.wantCode, tt.want)
			calls := mustRead(t, log)
			checkAttestCall(t, calls, tt.verified, tt.tag, tt.id)
			checkInstalled(t, r, tt.wantCode == 0)
			checkDownloadsFromCurrentRepo(t, calls)
			bundle := "--bundle " + filepath.Join(s.root, "attestations", tt.tag+".intoto.jsonl") + " "
			if tt.id.bundle && tt.verified && !strings.Contains(attestLine(calls), bundle) {
				t.Errorf("attestation verify does not read the Action's bundle %q:\n%s", bundle, calls)
			}
		})
	}
}

// actionTree copies install.sh into a fresh Action checkout whose
// attestations/ holds the tag's bundle as a file, a link or not at all.
func actionTree(t *testing.T, tag, bundle string) string {
	t.Helper()
	root := t.TempDir()
	script := mustRead(t, filepath.Join(repoRoot, "action", "install.sh"))
	mustWrite(t, filepath.Join(root, "action", "install.sh"), script, 0o755)
	dir := filepath.Join(root, "attestations")
	path := filepath.Join(dir, tag+".intoto.jsonl")
	switch bundle {
	case "file":
		mustWrite(t, path, "{}\n", 0o600)
	case "link":
		mustWrite(t, filepath.Join(root, "elsewhere"), "{}\n", 0o600)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, "elsewhere"), path); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func checkDownloadsFromCurrentRepo(t *testing.T, calls string) {
	t.Helper()
	for _, line := range strings.Split(calls, "\n") {
		if strings.HasPrefix(line, "release download") && !strings.Contains(line, "--repo Ludocius/creep ") {
			t.Errorf("asset downloaded from another repository: %s", line)
		}
	}
}

func checkInstalled(t *testing.T, r result, want bool) {
	t.Helper()
	path, ok := r.outputs["path"]
	if ok != want {
		t.Fatalf("path output %q, want one: %v\n%s", path, want, r.out)
	}
	if want && mustRead(t, path) != "#!/bin/sh\necho fake creep\n" {
		t.Errorf("installed binary is not the archive's creep")
	}
}

// creep-path skips the download and verification, loudly, and only for an
// executable file.
func TestInstallCreepPath(t *testing.T) {
	tests := []struct {
		name     string
		mode     os.FileMode
		wantCode int
		want     string
	}{
		{"executable", 0o755, 0, "unverified local binary"},
		{"not executable", 0o600, 1, "not an executable file"},
		{"missing", 0, 1, "not an executable file"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t)
			s.fake("gh", `echo "gh must not run" >&2; exit 9`)
			path := filepath.Join(t.TempDir(), "creep")
			if tt.mode != 0 {
				mustWrite(t, path, "#!/bin/sh\n", tt.mode)
			}
			s.env = map[string]string{"CREEP_PATH": path, "RUNNER_OS": "Linux", "RUNNER_ARCH": "X64"}
			r := s.run("install.sh")
			wantCode(t, r, tt.wantCode, tt.want)
			if strings.Contains(r.out, "gh must not run") {
				t.Error("creep-path still called gh")
			}
			if (r.outputs["path"] == path) != (tt.wantCode == 0) {
				t.Errorf("path output %q", r.outputs["path"])
			}
		})
	}
}
