package releasescripts

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	tagScript    = "../../../.github/scripts/release-tag.sh"
	prepScript   = "../../../.github/scripts/release-prep-pr.sh"
	verifyScript = "../../../.github/scripts/release-verify.sh"
)

// fakeTrainGH logs every call and answers a write as GitHub does, or with
// the error of the case it is told to fail in FAKE_FAIL. The GraphQL body is
// appended to $GH_LOG.commit and the pull request's to $GH_LOG.probe.
const fakeTrainGH = `#!/usr/bin/env bash
printf '%s\n' "${*//$'\n'/ }" >> "$GH_LOG"
refuse() { echo "gh: $1" >&2; exit 1; }
case "$*" in
"api -X POST repos/Ludocius/creep/git/tags "*)
  [ "${FAKE_FAIL:-}" != object ] || refuse "Resource not accessible by integration (HTTP 403)"
  echo "${FAKE_OBJECT:-` + fakeBranchHead + `}" ;;
"api -X POST repos/Ludocius/creep/git/refs "*)
  case "${FAKE_FAIL:-}" in
  exists) refuse "Reference already exists (HTTP 422)" ;;
  ruleset) refuse "Repository rule violations found: Cannot create ref due to creations being restricted. (HTTP 422)" ;;
  hostile) refuse $'x\n::warning::y\e[31m' ;;
  esac ;;
"api users/creep-packages%5Bbot%5D --jq .id") echo "${FAKE_BOT_ID-41898282}" ;;
"api graphql --input "*)
  cat "$4" >> "$GH_LOG.commit"
  [ "${FAKE_FAIL:-}" != commit ] || refuse "Expected branch to point to another commit"
  echo oid ;;
"api -X POST repos/Ludocius/creep/pulls "*)
  for arg in "$@"; do case "$arg" in body=@*) cat "${arg#body=@}" >> "$GH_LOG.probe" ;; esac; done
  [ "${FAKE_FAIL:-}" != pull ] || refuse "Resource not accessible by integration (HTTP 403)"
  echo 900 ;;
"api -X POST repos/Ludocius/creep/issues/900/labels "*)
  [ "${FAKE_FAIL:-}" != label ] || refuse "Forbidden (HTTP 403)" ;;
*) echo "unexpected call: $*" >&2; exit 2 ;;
esac
`

func trainEnv(extra ...string) map[string]string {
	env := map[string]string{"GH_TOKEN": validToken, "GITHUB_REPOSITORY": "Ludocius/creep", "GITHUB_RUN_ID": "42", "RELEASE_APP_SLUG": "creep-packages"}
	for _, e := range extra {
		k, v, _ := strings.Cut(e, "=")
		env[k] = v
	}
	return env
}

// Protection (#775, ADR 0048): the script that holds the tag-creating token
// creates exactly one annotated tag, on exactly the commit it is given, and
// nothing on bad input or when GitHub refuses. It never moves or deletes a
// ref, and a tag that exists fails.
func TestReleaseTagScript(t *testing.T) {
	const object = "api -X POST repos/Ludocius/creep/git/tags -f tag=v0.14.0 -f message=v0.14.0  Created by https://github.com/Ludocius/creep/actions/runs/42 -f object=" + fakeHead + " -f type=commit --jq .sha\n"
	const create = "api -X POST repos/Ludocius/creep/git/refs -f ref=refs/tags/v0.14.0 -f sha=" + fakeBranchHead + " --silent\n"
	tests := []struct {
		name  string
		args  []string
		env   string
		code  int
		want  string
		calls string
	}{
		{"final", []string{"v0.14.0", fakeHead}, "", 0, "created v0.14.0 on " + fakeHead, object + create},
		{"candidate", []string{"v0.14.0-rc.1", fakeHead}, "", 0, "created v0.14.0-rc.1", strings.ReplaceAll(object+create, "v0.14.0", "v0.14.0-rc.1")},
		{"tag exists", []string{"v0.14.0", fakeHead}, "FAKE_FAIL=exists", 1, "v0.14.0 already exists; no tag was created", object + create},
		{"ruleset not applied", []string{"v0.14.0", fakeHead}, "FAKE_FAIL=ruleset", 1, "its bypass in the release-tag-creation ruleset", object + create},
		{"no Contents write", []string{"v0.14.0", fakeHead}, "FAKE_FAIL=object", 1, "refused the tag object", object},
		{"no tag object", []string{"v0.14.0", fakeHead}, "FAKE_OBJECT=null", 1, "returned no tag object", object},
		{"hostile error", []string{"v0.14.0", fakeHead}, "FAKE_FAIL=hostile", 1, "refused v0.14.0: gh: x::warning::y[31m", object + create},
		{"no arguments", nil, "", 1, "the tag must be", ""},
		{"not a version", []string{"main", fakeHead}, "", 1, "the tag must be", ""},
		{"second candidate", []string{"v0.14.0-rc.2", fakeHead}, "", 1, "the tag must be", ""},
		{"leading zero", []string{"v0.014.0", fakeHead}, "", 1, "the tag must be", ""},
		{"second line", []string{"v0.14.0\nx", fakeHead}, "", 1, "the tag must be", ""},
		{"branch for a commit", []string{"v0.14.0", "main"}, "", 1, "the commit must be", ""},
		{"no commit", []string{"v0.14.0"}, "", 1, "the commit must be", ""},
		{"no token", []string{"v0.14.0", fakeHead}, "GH_TOKEN=", 1, "GH_TOKEN is empty", ""},
		{"other repository name", []string{"v0.14.0", fakeHead}, "GITHUB_REPOSITORY=a/b/../c", 1, "GITHUB_REPOSITORY", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runBash(t, tagScript, fakeTrainGH, "", trainEnv(tt.env), tt.args...)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) || r.calls != tt.calls {
				t.Fatalf("exit %d, output %q, calls:\n%s\nwant exit %d, %q, calls:\n%s", r.code, r.out, r.calls, tt.code, tt.want, tt.calls)
			}
			if strings.Contains(r.out, validToken) || strings.Contains(r.out, "\n::warning::") {
				t.Errorf("the output holds the token or a workflow command: %q", r.out)
			}
		})
	}
}

// Protection (#775): the prep pull request changes README.md only, on a
// fresh branch off the checked commit, signed off by the App; the script
// never writes main, never merges, and stops at the first refusal.
func TestReleasePrepScript(t *testing.T) {
	readme := filepath.Join(t.TempDir(), "README.md")
	mustWrite(t, readme, "# creep \"quoted\"\n")
	empty := filepath.Join(t.TempDir(), "empty.md")
	mustWrite(t, empty, "")
	const (
		bot    = "api users/creep-packages%5Bbot%5D --jq .id\n"
		branch = "api -X POST repos/Ludocius/creep/git/refs -f ref=refs/heads/release-prep/v0.14.0 -f sha=" + fakeHead + " --silent\n"
		pull   = "api -X POST repos/Ludocius/creep/pulls -f head=release-prep/v0.14.0 -f base=main -f title=chore(release): prepare v0.14.0 -F body=@"
		label  = "api -X POST repos/Ludocius/creep/issues/900/labels -f labels[]=type/chore -f labels[]=skip-changelog --silent\n"
	)
	good := []string{"v0.14.0", fakeHead, readme}
	tests := []struct {
		name  string
		args  []string
		env   string
		code  int
		want  string
		calls int
	}{
		{"opens it", good, "", 0, "opened https://github.com/Ludocius/creep/pull/900", 5},
		{"branch left by an earlier run", good, "FAKE_FAIL=exists", 1, "delete it and dispatch the release again", 2},
		{"branch moved", good, "FAKE_FAIL=commit", 1, "Expected branch", 3},
		{"pull request refused", good, "FAKE_FAIL=pull", 1, "cannot open the pull request", 4},
		{"label refused", good, "FAKE_FAIL=label", 1, "cannot label pull request #900", 5},
		{"no bot account", good, "FAKE_BOT_ID=", 1, "no numeric id", 1},
		{"candidate", []string{"v0.14.0-rc.1", fakeHead, readme}, "", 1, "must be a final", 0},
		{"JSON in the version", []string{`v0.14.0"}`, fakeHead, readme}, "", 1, "must be a final", 0},
		{"no commit", []string{"v0.14.0", "main", readme}, "", 1, "full commit ID", 0},
		{"no README", []string{"v0.14.0", fakeHead, readme + ".gone"}, "", 1, "no drafted README.md", 0},
		{"empty README", []string{"v0.14.0", fakeHead, empty}, "", 1, "no drafted README.md", 0},
		{"no token", good, "GH_TOKEN=", 1, "GH_TOKEN is empty", 0},
		{"text in the slug", good, `RELEASE_APP_SLUG=x"y`, 1, "not a GitHub App slug", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runBash(t, prepScript, fakeTrainGH, "", trainEnv(tt.env), tt.args...)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) || strings.Count(r.calls, "\n") != tt.calls {
				t.Fatalf("exit %d, output %q, calls:\n%s\nwant exit %d, %q and %d calls", r.code, r.out, r.calls, tt.code, tt.want, tt.calls)
			}
			if tt.code != 0 {
				return
			}
			if !strings.HasPrefix(r.calls, bot+branch+"api graphql ") || !strings.Contains(r.calls, pull) || !strings.HasSuffix(r.calls, label) {
				t.Errorf("calls:\n%s", r.calls)
			}
			checkPrepCommit(t, r.commit, "# creep \"quoted\"\n")
			if strings.Contains(r.probe, "[x]") || !strings.Contains(r.probe, "the train tags `v0.14.0-rc.1` there") {
				t.Errorf("pull request body:\n%s", r.probe)
			}
		})
	}
}

// checkPrepCommit fails unless request commits exactly readme as README.md
// on the prep branch at the checked commit, with the bot's sign-off.
func checkPrepCommit(t *testing.T, request, readme string) {
	t.Helper()
	var got struct {
		Variables struct {
			Input struct {
				Branch struct {
					Repo string `json:"repositoryNameWithOwner"`
					Name string `json:"branchName"`
				} `json:"branch"`
				Head    string `json:"expectedHeadOid"`
				Message struct {
					Headline string `json:"headline"`
					Body     string `json:"body"`
				} `json:"message"`
				Files map[string][]map[string]string `json:"fileChanges"`
			} `json:"input"`
		} `json:"variables"`
	}
	if err := json.Unmarshal([]byte(request), &got); err != nil {
		t.Fatalf("the commit request is not JSON: %v\n%s", err, request)
	}
	in := got.Variables.Input
	if in.Branch.Repo != "Ludocius/creep" || in.Branch.Name != "release-prep/v0.14.0" || in.Head != fakeHead ||
		in.Message.Headline != "chore(release): prepare v0.14.0" ||
		in.Message.Body != "Signed-off-by: creep-packages[bot] <41898282+creep-packages[bot]@users.noreply.github.com>" {
		t.Errorf("commit request %+v", in)
	}
	added := in.Files["additions"]
	if len(in.Files) != 1 || len(added) != 1 || added[0]["path"] != "README.md" || added[0]["contents"] != base64.StdEncoding.EncodeToString([]byte(readme)) {
		t.Errorf("file changes %+v, want README.md alone", in.Files)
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
