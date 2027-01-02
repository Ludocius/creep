package releasescripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	nextScript   = "../../../.github/scripts/release-next.sh"
	verifyScript = "../../../.github/scripts/release-verify.sh"
)

func trainEnv(extra ...string) map[string]string {
	env := map[string]string{"GH_TOKEN": validToken, "GITHUB_REPOSITORY": "Ludocius/creep", "GITHUB_RUN_ID": "42"}
	for _, e := range extra {
		k, v, _ := strings.Cut(e, "=")
		env[k] = v
	}
	return env
}

// Protection (#775, #795, ADR 0048): the maintainer runs what this prints, so
// a command names exactly the checked commit and a tag of the grammar, and
// bad input prints none. The script itself calls nothing.
func TestReleaseNextScript(t *testing.T) {
	const noCalls = "#!/usr/bin/env bash\necho \"$*\" >> \"$GH_LOG\"\n"
	tests := []struct {
		name string
		args []string
		env  string
		code int
		want []string
	}{
		{"candidate", []string{"tag", "v0.14.0-rc.1", fakeHead}, "", 0, []string{"\ngit tag -s v0.14.0-rc.1 -m v0.14.0-rc.1 " + fakeHead + "\ngit push origin refs/tags/v0.14.0-rc.1\n"}},
		{"final", []string{"tag", "v0.14.0", fakeHead}, "", 0, []string{"\ngit tag -s v0.14.0 -m v0.14.0 " + fakeHead + "\ngit push origin refs/tags/v0.14.0\n"}},
		{"prep", []string{"prep", "v0.14.0", fakeHead}, "", 0, []string{"\ngit switch -c release-prep/v0.14.0 " + fakeHead + "\ngh run download 42 --name release-readme --dir ../creep-release-readme-42\ncp ../creep-release-readme-42/README.md README.md\n", "\ngit push -u origin release-prep/v0.14.0\n"}},
		{"prep of a candidate", []string{"prep", "v0.14.0-rc.1", fakeHead}, "", 1, []string{"must be a final"}},
		{"prep without a run", []string{"prep", "v0.14.0", fakeHead}, "GITHUB_RUN_ID=", 1, []string{"GITHUB_RUN_ID"}},
		{"no arguments", nil, "", 1, []string{"the tag must be"}},
		{"another step", []string{"final", "v0.14.0", fakeHead}, "", 1, []string{"must be prep or tag"}},
		{"not a version", []string{"tag", "main", fakeHead}, "", 1, []string{"the tag must be"}},
		{"second candidate", []string{"tag", "v0.14.0-rc.2", fakeHead}, "", 1, []string{"the tag must be"}},
		{"shell text", []string{"tag", "v0.14.0;id", fakeHead}, "", 1, []string{"the tag must be"}},
		{"second line", []string{"tag", "v0.14.0\nx", fakeHead}, "", 1, []string{"the tag must be"}},
		{"branch for a commit", []string{"tag", "v0.14.0", "main"}, "", 1, []string{"the commit must be"}},
		{"no commit", []string{"tag", "v0.14.0"}, "", 1, []string{"the commit must be"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runBash(t, nextScript, noCalls, "", trainEnv(tt.env), tt.args...)
			if r.code != tt.code || r.calls != "" {
				t.Fatalf("exit %d, output %q, calls %q; want exit %d and no call", r.code, r.out, r.calls, tt.code)
			}
			for _, want := range tt.want {
				if !strings.Contains(r.out, want) {
					t.Errorf("output lacks %q:\n%s", want, r.out)
				}
			}
			if tt.code != 0 && strings.Contains(r.out, "```") {
				t.Errorf("a refusal printed commands:\n%s", r.out)
			}
		})
	}
}

// fakeVerifyGH downloads a release into the working directory: every
// archive but FAKE_MISSING, a checksums.txt without FAKE_UNLISTED, and a
// linux/amd64 creep that prints FAKE_VERSION. An attestation of FAKE_FORGED
// does not verify.
const fakeVerifyGH = `#!/usr/bin/env bash
printf '%s\n' "$*" >> "$GH_LOG"
if [ "$1" = attestation ]; then [ "$3" != "${FAKE_FORGED:-}" ]; exit; fi
printf '#!/bin/sh\necho "creep %s"\necho commit\n' "${FAKE_VERSION:-v0.14.0-rc.1}" > creep
chmod +x creep
for p in darwin_amd64.tar.gz darwin_arm64.tar.gz linux_amd64.tar.gz linux_arm64.tar.gz windows_amd64.zip windows_arm64.zip; do
  tar -czf "creep_0.14.0-rc.1_$p" creep
  [ "$p" = "${FAKE_UNLISTED:-}" ] || sha256sum "creep_0.14.0-rc.1_$p" >> checksums.txt
done
rm -f creep "creep_0.14.0-rc.1_${FAKE_MISSING:-none}"
if [ -n "${FAKE_TAMPERED:-}" ]; then echo x >> "creep_0.14.0-rc.1_$FAKE_TAMPERED"; fi
`

// fakeCosign logs its arguments beside gh's calls and answers FAKE_COSIGN.
const fakeCosign = "#!/bin/sh\necho \"cosign $*\" >> \"$GH_LOG\"\nexit \"${FAKE_COSIGN:-0}\"\n"

// Protection (#775): the final tag needs every check a user is told to run
// to pass on the published candidate.
func TestReleaseVerifyScript(t *testing.T) {
	tests := []struct {
		name, env string
		tag       string
		code      int
		want      string
	}{
		{name: "verifies", want: "v0.14.0-rc.1 verifies"},
		{name: "signature refused", env: "FAKE_COSIGN=3", code: 3},
		{name: "archive missing", env: "FAKE_MISSING=windows_arm64.zip", code: 1, want: "has no creep_0.14.0-rc.1_windows_arm64.zip"},
		{name: "archive tampered with", env: "FAKE_TAMPERED=darwin_arm64.tar.gz", code: 1, want: "FAILED"},
		{name: "archive not in checksums.txt", env: "FAKE_UNLISTED=linux_arm64.tar.gz", code: 1, want: "does not list creep_0.14.0-rc.1_linux_arm64.tar.gz"},
		{name: "provenance refused", env: "FAKE_FORGED=creep_0.14.0-rc.1_windows_amd64.zip", code: 1},
		{name: "binary of another version", env: "FAKE_VERSION=v0.14.0-rc.10", code: 1, want: "does not print v0.14.0-rc.1"},
		{name: "not a tag", tag: "main", code: 2, want: "the tag must be"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin, dir := t.TempDir(), t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "cosign"), []byte(fakeCosign), 0o700); err != nil { //nolint:gosec // G306: the fake must be executable
				t.Fatal(err)
			}
			tag := tt.tag
			if tag == "" {
				tag = "v0.14.0-rc.1"
			}
			env := trainEnv(tt.env)
			env["PATH"] = bin + string(os.PathListSeparator) + os.Getenv("PATH")
			// runBash puts gh first on PATH; the fake lives there too.
			gh := filepath.Join(bin, "gh")
			if err := os.WriteFile(gh, []byte(fakeVerifyGH), 0o700); err != nil { //nolint:gosec // G306: the fake must be executable
				t.Fatal(err)
			}
			r := runBash(t, verifyScript, fakeVerifyGH, "", env, tag, dir)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, output %q; want exit %d and %q", r.code, r.out, tt.code, tt.want)
			}
			if tt.code == 0 && (strings.Count(r.calls, "attestation verify creep_0.14.0-rc.1_") != 6 || strings.Count(r.calls, "cosign verify-blob --certificate-identity https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/v0.14.0-rc.1 ") != 1) {
				t.Errorf("calls:\n%s", r.calls)
			}
		})
	}
	if r := runBash(t, verifyScript, fakeVerifyGH, "", trainEnv(), "v0.14.0-rc.1", filepath.Join(t.TempDir(), "gone")); r.code != 2 || r.calls != "" {
		t.Errorf("missing directory: exit %d, calls %q", r.code, r.calls)
	}
}

// #775: the train runs the commands users are given, so an edit to one side
// alone fails here.
func TestReleaseVerifyMatchesTheDocs(t *testing.T) {
	script := strings.Join(strings.Fields(strings.ReplaceAll(readRepo(t, ".github/scripts/release-verify.sh"), "\\\n", " ")), " ")
	toScript := strings.NewReplacer("'", `"`, "vX.Y.Z", "$tag", "creep_X.Y.Z_linux_amd64.tar.gz", `"$archive"`)
	for doc, start := range map[string]string{
		"SECURITY.md":             "For release `vX.Y.Z`, with cosign v3+ and the GitHub CLI:\n\n```sh\n",
		"website/docs/install.md": "on linux/amd64:\n\n```sh\n",
	} {
		_, block, ok := strings.Cut(readRepo(t, doc), start)
		if !ok {
			t.Fatalf("%s has no verification commands after %q", doc, start)
		}
		block, _, _ = strings.Cut(block, "\n```")
		var commands []string
		for _, line := range strings.Split(strings.ReplaceAll(block, "\\\n", " "), "\n") {
			if line = strings.Join(strings.Fields(line), " "); line != "" && !strings.HasPrefix(line, "#") {
				commands = append(commands, toScript.Replace(line))
			}
		}
		if len(commands) != 3 {
			t.Errorf("%s has %d verification commands, want 3: %q", doc, len(commands), commands)
		}
		for _, c := range commands {
			if !strings.Contains(script, c) {
				t.Errorf("release-verify.sh does not run %s's %q", doc, c)
			}
		}
	}
}

// Protection (S15): gh attestation verify checks the tag only when told to,
// so every copy of the command must end by binding it. HasSuffix also refuses
// a command whose failure is ignored (|| true).
func TestAttestationChecksBindTheTag(t *testing.T) {
	for _, tt := range []struct {
		file string
		want []string // how each command in the file ends, in order
	}{
		{".github/workflows/release.yml", []string{`--source-ref "$GITHUB_REF"`}},
		{".github/scripts/release-verify.sh", []string{`--source-ref "refs/tags/$tag"`}},
		{".goreleaser.yaml", []string{"--source-ref 'refs/tags/{{ .Tag }}'"}},
		{"website/docs/install.md", []string{"--source-ref 'refs/tags/vX.Y.Z'"}},
		{"SECURITY.md", []string{"--source-ref 'refs/tags/vX.Y.Z'", "--source-ref 'refs/tags/vX.Y.Z'"}}, // current and before v0.7.0
	} {
		t.Run(tt.file, func(t *testing.T) {
			var commands []string
			for _, line := range strings.Split(strings.ReplaceAll(readRepo(t, tt.file), "\\\n", " "), "\n") {
				if line = strings.Join(strings.Fields(line), " "); strings.HasPrefix(line, "gh attestation verify ") {
					commands = append(commands, line)
				}
			}
			if len(commands) != len(tt.want) {
				t.Fatalf("%d gh attestation verify commands, want %d: %q", len(commands), len(tt.want), commands)
			}
			for i, c := range commands {
				if !strings.HasSuffix(c, " "+tt.want[i]) {
					t.Errorf("command does not end with %q:\n%s", tt.want[i], c)
				}
			}
		})
	}
}
