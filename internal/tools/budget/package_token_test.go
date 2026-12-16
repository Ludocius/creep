package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	packageTokenRef = "${{ steps.package-token.outputs.token }}" //nolint:gosec // G101: a workflow expression naming the step output, not a credential
	appKeyRef       = "${{ secrets.PACKAGE_APP_PRIVATE_KEY }}"   //nolint:gosec // G101: a workflow expression naming the secret, not a credential
	// mintStep mints the one-hour App installation token (#429, ADR 0040):
	// pinned action, this repository only, Contents and Pull requests write.
	mintStep = "      - name: Mint the package token\n        id: package-token\n" +
		"        uses: actions/create-github-app-token@f418cff399f7aef4c2f0ad47e25ca7a6abbdd6fc # v3.4.0\n" +
		"        with:\n          client-id: ${{ vars.PACKAGE_APP_ID }}\n          private-key: " + appKeyRef + "\n" +
		"          owner: ${{ github.repository_owner }}\n          repositories: creep\n" +
		"          permission-contents: write\n          permission-pull-requests: write\n"
	// The push step also gets the App's slug, for the bot's Signed-off-by
	// trailer (#452); the token still reaches only these two steps.
	packagePushStep = mintStep + "      - name: Open the cask and manifest pull request\n        env:\n          PACKAGE_REPOS_TOKEN: " + packageTokenRef +
		"\n          PACKAGE_APP_SLUG: ${{ steps.package-token.outputs.app-slug }}\n        run: bash .github/scripts/package-repos.sh \"$GITHUB_REF_NAME\" dist\n"
	packageVerifyRun = "--bundle dist/checksums.txt.sigstore.json dist/checksums.txt\n"
	// The same signer the release job verifies: this workflow at this tag.
	packageIdentity = "            --certificate-identity \"https://github.com/${GITHUB_REPOSITORY}/.github/workflows/release.yml@${GITHUB_REF}\" \\\n            --certificate-oidc-issuer https://token.actions.githubusercontent.com \\\n            " + packageVerifyRun
	packagePerms    = "    permissions:\n      contents: read # the push script and the published checksums.txt\n" +
		"      actions: read # this run's job states, for the package-verify wait\n    steps:\n"
	// The push job is approved with the other release jobs (#685), so it
	// needs what they need and starts by waiting for package-verify.
	packageNeeds = "\n  package-repos:\n    needs: [ancestry, bench-gate]\n"
	packageIf    = "    if: github.event_name == 'push' && !contains(github.ref_name, '-')\n"
	// The verify job (v0.8.1 release pentest P5): cosign runs there, after
	// the release, read-only and with no secret, never next to the App key.
	verifyNeeds = "\n  package-verify:\n    needs: release\n"
	verifyPerms = "    permissions:\n      contents: read # the published checksums.txt\n    steps:\n"
	// packageWait holds the App key back until package-verify succeeded
	// (#685); packageChecksums takes the file it checked from the published,
	// immutable release.
	packageWait = "      - name: Wait for package-verify\n        env:\n          GH_TOKEN: ${{ github.token }}\n" +
		"        run: bash .github/scripts/wait-job.sh package-verify 10800\n"
	packageManifests = "      - uses: actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333 # v8.0.2\n        with:\n" +
		"          name: package-manifests\n          path: dist\n"
	// The script fails closed unless the release is immutable and the file
	// matches the asset digest GitHub reports (v0.11 release pentest P1);
	// rawChecksums is the unchecked download it replaced.
	packageChecksums = "      - name: Take checksums.txt from the immutable published release\n        env:\n          GH_TOKEN: ${{ github.token }}\n" +
		"        run: bash .github/scripts/release-checksums.sh \"$GITHUB_REF_NAME\" dist\n"
	rawChecksums = "      - name: Take checksums.txt from the immutable published release\n        env:\n          GH_TOKEN: ${{ github.token }}\n" +
		"        run: gh release download \"$GITHUB_REF_NAME\" --repo \"$GITHUB_REPOSITORY\" --dir dist --pattern checksums.txt\n"
	// cosignStep is the third-party installer the key's job must never run.
	cosignStep      = "      - uses: sigstore/cosign-installer@881c63bd87e38389154debd8331404ce7ca8a3ab # v4.1.4\n"
	packageCheckout = "        with:\n          persist-credentials: false\n" + packageWait
	// The preflight job (#413): read-only, no build tools, gating release.
	preflightStep     = mintStep + "      - name: Preflight the package token\n        env:\n          PACKAGE_REPOS_TOKEN: " + packageTokenRef + "\n        run: bash .github/scripts/package-token-preflight.sh \"$GITHUB_REF_NAME\"\n"
	preflightPerms    = "    permissions:\n      contents: read # the preflight script\n    steps:\n"
	preflightCheckout = "        with:\n          persist-credentials: false\n      - name: Mint the package token\n"
	// releaseWait: right after its checkout, before setup-go, goreleaser or
	// cosign, the release job waits for the preflight to succeed (#413, #685).
	releaseWait = "          persist-credentials: false\n      - name: Wait for the package-token preflight\n        env:\n" +
		"          GH_TOKEN: ${{ github.token }}\n        run: bash .github/scripts/wait-job.sh package-token 1800\n" +
		"      - uses: actions/setup-go@"
	preflightNeeds = "\n  package-token:\n    needs: [ancestry, bench-gate]\n"
	// packageJobRunner is the only runner a job holding the token may use.
	packageJobRunner = "    runs-on: ubuntu-latest\n"
)

// packageJobKeys are job keys that would run a token step in another image, with
// an injected shell environment or next to other containers (v0.8 audit).
var packageJobKeys = []string{"    container:", "    services:", "    env:", "    defaults:"}

var jobHeader = regexp.MustCompile(`\n  [a-z][a-z0-9-]*:\n`)

// workflowKeys are top-level release.yml keys that reach every job's steps,
// the token steps included (v0.8.1 release pentest P6).
var workflowKeys = regexp.MustCompile(`(?m)^(env|defaults):`)

// usesLine is any action reference; githubAction is the only kind the job
// holding the App key may run: GitHub's own, pinned by SHA (v0.8.1 release
// pentest P5).
var (
	usesLine     = regexp.MustCompile(`(?m)^[ -]*uses:.*$`)
	githubAction = regexp.MustCompile(`^ *(- )?uses: actions/[a-z-]+@[0-9a-f]{40} `)
)

// Protection (#344, #413, #429, ADR 0033, ADR 0040, v0.5 release review R1,
// A2): the token that opens the cask and manifest pull request is minted from
// the App key in the `release` environment, scoped to this repository with
// Contents and Pull requests write, and reaches only two steps, each in its
// own job on a runner that never ran goreleaser: the preflight that release
// waits for, and the push step, which waits until package-verify re-verified
// checksums.txt on another runner, so cosign never runs next to the key
// (v0.8.1 P5), and takes that file from the published release (#685). No
// long-lived token remains. goreleaser never gets it and never uploads the
// cask or the manifest.
func TestPackageReposTokenOnlyInPushStep(t *testing.T) {
	workflows, err := filepath.Glob(filepath.Join(repoRoot, ".github", "workflows", "*.y*ml"))
	if err != nil || len(workflows) == 0 {
		t.Fatalf("no workflows found: %v", err)
	}
	for _, path := range workflows {
		data, err := os.ReadFile(path) //nolint:gosec // G304: the repository's own workflows
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"PACKAGE_REPOS_TOKEN", "PACKAGE_APP_PRIVATE_KEY"} {
			if filepath.Base(path) != "release.yml" && strings.Contains(string(data), name) {
				t.Errorf("%s names %s; only release.yml may", filepath.Base(path), name)
			}
		}
	}
	release, config := releaseFiles(t)
	if problem := packageTokenProblem(release, config); problem != "" {
		t.Fatal(problem)
	}
	checkTokenMutations(t, release, config, []tokenMutation{
		{"key in the release job", "release.yml", "      - uses: actions/upload-artifact@", "      - name: x\n        env:\n          T: " + appKeyRef + "\n      - uses: actions/upload-artifact@", "exactly twice"},
		{"token on the verify step", "release.yml", "          GH_TOKEN: ${{ github.token }}\n        run: |\n          gh release download", "          GH_TOKEN: " + packageTokenRef + "\n        run: |\n          gh release download", "exactly twice"},
		{"long-lived token back", "release.yml", "PACKAGE_REPOS_TOKEN: " + packageTokenRef + "\n          PACKAGE_APP_SLUG:", "PACKAGE_REPOS_TOKEN: ${{ secrets.PACKAGE_REPOS_TOKEN }}\n          PACKAGE_APP_SLUG:", "secrets.PACKAGE_REPOS_TOKEN"},
		{"push step without the App slug", "release.yml", "\n          PACKAGE_APP_SLUG: ${{ steps.package-token.outputs.app-slug }}\n", "\n", "no push step"},
		{"token for every repository", "release.yml", "          repositories: creep\n          permission-contents: write\n          permission-pull-requests: write\n      - name: Open", "          permission-contents: write\n          permission-pull-requests: write\n      - name: Open", "exactly twice"},
		{"token with every App permission", "release.yml", "          permission-pull-requests: write\n      - name: Open", "      - name: Open", "exactly twice"},
		{"unpinned mint action", "release.yml", "actions/create-github-app-token@f418cff399f7aef4c2f0ad47e25ca7a6abbdd6fc # v3.4.0\n        with:\n          client-id: ${{ vars.PACKAGE_APP_ID }}\n          private-key: " + appKeyRef + "\n          owner: ${{ github.repository_owner }}\n          repositories: creep\n          permission-contents: write\n          permission-pull-requests: write\n      - name: Open", "actions/create-github-app-token@v3\n        with:\n          client-id: ${{ vars.PACKAGE_APP_ID }}\n          private-key: " + appKeyRef + "\n          owner: ${{ github.repository_owner }}\n          repositories: creep\n          permission-contents: write\n          permission-pull-requests: write\n      - name: Open", "exactly twice"},
		{"push job in a container", "release.yml", packageNeeds, packageNeeds + "    container: alpine:3\n", "package-repos job must not set container:"},
		{"push job with services", "release.yml", packageNeeds, packageNeeds + "    services:\n      db:\n        image: x\n", "package-repos job must not set services:"},
		{"push job with a job env", "release.yml", packageNeeds, packageNeeds + "    env:\n      BASH_ENV: /tmp/x\n", "package-repos job must not set env:"},
		{"push job with defaults", "release.yml", packageNeeds, packageNeeds + "    defaults:\n      run:\n        shell: sh\n", "package-repos job must not set defaults:"},
		{"workflow env", "release.yml", "\njobs:\n", "\nenv:\n  BASH_ENV: /tmp/x\n\njobs:\n", "workflow-level env: or defaults:"},
		{"workflow defaults", "release.yml", "\njobs:\n", "\ndefaults:\n  run:\n    shell: sh\n\njobs:\n", "workflow-level env: or defaults:"},
		{"push job on a self-hosted runner", "release.yml", packageNeeds + packageIf + "    runs-on: ubuntu-latest\n", packageNeeds + packageIf + "    runs-on: [self-hosted, linux]\n", "package-repos job must run on ubuntu-latest"},
		{"push step outside its job", "release.yml", "      - name: Open the cask and manifest pull request\n", "  other:\n    steps:\n      - name: Open the cask and manifest pull request\n", "package-repos job has no push step"},
		{"all secrets elsewhere", "release.yml", "GITHUB_TOKEN: ${{ github.token }}", "GITHUB_TOKEN: ${{ toJSON(secrets) }}", "toJSON(secrets"},
		{"indexed secret elsewhere", "release.yml", "GITHUB_TOKEN: ${{ github.token }}", "GITHUB_TOKEN: ${{ secrets['PACKAGE_APP_PRIVATE_KEY'] }}", "secrets["},
		{"push job without the environment", "release.yml", packageNeeds + packageIf + "    runs-on: ubuntu-latest\n    environment: release\n", packageNeeds + packageIf + "    runs-on: ubuntu-latest\n", "release environment"},
		{"push job does not wait for the verify", "release.yml", packageWait, "", "wait for package-verify"},
		{"push job waits for another job", "release.yml", "wait-job.sh package-verify 10800", "wait-job.sh release 10800", "wait for package-verify"},
		{"push job waits after the mint", "release.yml", packageWait + packageManifests + packageChecksums + mintStep, packageManifests + packageChecksums + mintStep + packageWait, "wait for package-verify"},
		{"push job installs cosign", "release.yml", "          name: package-manifests\n          path: dist\n", "          name: package-manifests\n          path: dist\n" + cosignStep, "only GitHub's own actions"},
		{"push job runs a tag-pinned action", "release.yml", "          name: package-manifests\n          path: dist\n", "          name: package-manifests\n          path: dist\n      - uses: actions/cache@v4\n", "only GitHub's own actions"},
		{"push job runs cosign", "release.yml", "          name: package-manifests\n          path: dist\n", "          name: package-manifests\n          path: dist\n      - run: cosign version\n", "must not run cosign"},
		{"push job takes an artifact's checksums", "release.yml", packageChecksums, "      - uses: actions/download-artifact@9000827ccba6bdab643e8b6fd33ac0654aef8333 # v8.0.2\n        with:\n          name: package-checksums\n          path: dist\n", "published release before the mint"},
		{"push job skips the immutable digest check", "release.yml", packageChecksums, rawChecksums, "published release before the mint"},
		{"push job takes checksums after the mint", "release.yml", packageChecksums + mintStep, mintStep + packageChecksums, "published release before the mint"},
		{"verify job before the release", "release.yml", verifyNeeds, "\n  package-verify:\n    needs: ancestry\n", "package-verify job must need release"},
		{"verify job holds a secret", "release.yml", verifyNeeds, verifyNeeds + "    environment: release\n", "package-verify job must hold no secret"},
		{"verify job writes", "release.yml", "      contents: read # the published checksums.txt\n", "      contents: write # the published checksums.txt\n", "package-verify job must hold exactly contents: read"},
		{"verify job in a container", "release.yml", verifyNeeds, verifyNeeds + "    container: alpine:3\n", "package-verify job must not set container:"},
		{"push job runs goreleaser", "release.yml", "          name: package-manifests\n          path: dist\n", "          name: package-manifests\n          path: dist\n      - run: bash .github/scripts/release-tools.sh\n", "goreleaser"},
		{"push without re-verifying", "release.yml", packageVerifyRun, "--help\n", "verify-blob"},
		{"push job writes", "release.yml", "      contents: read # the push script", "      contents: write # the push script", "exactly contents: read"},
		{"push job gains a permission", "release.yml", "      actions: read # this run's job states, for the package-verify wait\n", "      actions: read # this run's job states, for the package-verify wait\n      id-token: write\n", "exactly contents: read"},
		{"push job persists credentials", "release.yml", "          persist-credentials: false\n" + packageWait, "          fetch-depth: 1\n" + packageWait, "persist-credentials"},
		{"any signer accepted", "release.yml", packageIdentity, "            --certificate-identity-regexp \".*\" \\\n            --certificate-oidc-issuer https://token.actions.githubusercontent.com \\\n            " + packageVerifyRun, "exact release identity"},
		{"identity regexp added", "release.yml", packageVerifyRun, "--certificate-identity-regexp x " + packageVerifyRun, "exact release identity"},
		{"other issuer", "release.yml", packageIdentity, strings.Replace(packageIdentity, "token.actions.githubusercontent.com", "issuer.invalid", 1), "exact release identity"},
		{"goreleaser uploads the cask", ".goreleaser.yaml", "    skip_upload: true\n", "    skip_upload: false\n", "skip_upload"},
		{"goreleaser holds a token", ".goreleaser.yaml", "    license: Apache-2.0\n", "    license: Apache-2.0\n    token: x\n", "skip_upload"},
	})
}

// Protection (#413, v0.8 review A4): the package-token job alone holds the
// preflight step, in the release environment, read-only, on a plain
// ubuntu-latest runner after ancestry, and release waits for its success
// before it builds anything (#685).
func TestPackageTokenPreflightJob(t *testing.T) {
	release, config := releaseFiles(t)
	checkTokenMutations(t, release, config, []tokenMutation{
		{"preflight outside its job", "release.yml", "      - name: Preflight the package token\n", "  other:\n    steps:\n      - name: Preflight the package token\n", "package-token job has no preflight step"},
		{"preflight without the environment", "release.yml", "    environment: release\n    permissions:\n      contents: read # the preflight", "    permissions:\n      contents: read # the preflight", "package-token job does not run in the release environment"},
		{"preflight gains a permission", "release.yml", "      contents: read # the preflight script\n", "      contents: read # the preflight script\n      pull-requests: write\n", "package-token job must hold exactly contents: read"},
		{"preflight persists credentials", "release.yml", preflightCheckout, "        with:\n          fetch-depth: 1\n      - name: Mint the package token\n", "package-token checkout"},
		{"preflight runs build tools", "release.yml", preflightCheckout, "        with:\n          persist-credentials: false\n      - run: bash .github/scripts/release-tools.sh\n      - name: Mint the package token\n", "package-token job must not run"},
		{"release does not wait for the preflight", "release.yml", releaseWait, "          persist-credentials: false\n      - uses: actions/setup-go@", "release job must wait for the package-token preflight"},
		{"release waits for another job", "release.yml", "wait-job.sh package-token 1800", "wait-job.sh ancestry 1800", "release job must wait for the package-token preflight"},
		{"release sets up Go before the wait", "release.yml", releaseWait, "          persist-credentials: false\n      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n" + strings.TrimPrefix(releaseWait, "          persist-credentials: false\n"), "release job must wait for the package-token preflight"},
		{"preflight does not wait for ancestry", "release.yml", preflightNeeds, "\n  package-token:\n", "package-token job must need ancestry"},
		{"preflight in a container", "release.yml", preflightNeeds, preflightNeeds + "    container: alpine:3\n", "package-token job must not set container:"},
		{"preflight with services", "release.yml", preflightNeeds, preflightNeeds + "    services:\n      db:\n        image: x\n", "package-token job must not set services:"},
		{"preflight with a job env", "release.yml", preflightNeeds, preflightNeeds + "    env:\n      BASH_ENV: /tmp/x\n", "package-token job must not set env:"},
		{"preflight with defaults", "release.yml", preflightNeeds, preflightNeeds + "    defaults:\n      run:\n        shell: sh\n", "package-token job must not set defaults:"},
		{"preflight on a self-hosted runner", "release.yml", preflightNeeds + "    if: github.event_name == 'push'\n    runs-on: ubuntu-latest\n", preflightNeeds + "    if: github.event_name == 'push'\n    runs-on: self-hosted\n", "package-token job must run on ubuntu-latest"},
	})
}

// tokenMutation replaces old with repl in file and expects a problem naming want.
type tokenMutation struct{ name, file, old, repl, want string }

func releaseFiles(t *testing.T) (release, config string) {
	t.Helper()
	release = strings.ReplaceAll(readRepoFile(t, ".github/workflows/release.yml"), "\r\n", "\n")
	config = strings.ReplaceAll(readRepoFile(t, ".goreleaser.yaml"), "\r\n", "\n")
	return release, config
}

// checkTokenMutations fails unless every mutation makes packageTokenProblem
// report it.
func checkTokenMutations(t *testing.T, release, config string, tests []tokenMutation) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, c := release, config
			target := &r
			if tt.file == ".goreleaser.yaml" {
				target = &c
			}
			if !strings.Contains(*target, tt.old) {
				t.Fatalf("%s lacks %q", tt.file, tt.old)
			}
			*target = strings.Replace(*target, tt.old, tt.repl, 1)
			if problem := packageTokenProblem(r, c); !strings.Contains(problem, tt.want) {
				t.Fatalf("problem %q, want one naming %q", problem, tt.want)
			}
		})
	}
}

// packageTokenProblem says why release.yml or .goreleaser.yaml would let the
// token reach more than the push step, or "" when they do not.
func packageTokenProblem(release, config string) string {
	switch {
	case strings.Contains(release, "secrets.PACKAGE_REPOS_TOKEN"):
		return "release.yml names secrets.PACKAGE_REPOS_TOKEN; the token is minted per run from the App (#429)"
	case strings.Count(release, "secrets.PACKAGE_APP_PRIVATE_KEY") != 2 || strings.Count(release, mintStep) != 2 ||
		strings.Count(release, "steps.package-token.outputs.token") != 2 || strings.Count(release, "PACKAGE_REPOS_TOKEN: "+packageTokenRef) != 2:
		return "release.yml must mint the package token exactly twice, each right before the step that holds it: the preflight and the push step"
	case strings.Contains(strings.ToLower(release), "tojson(secrets"):
		return "release.yml passes toJSON(secrets), which holds the token"
	case strings.Contains(release, "secrets["):
		return "release.yml indexes secrets[...], which can name the token"
	case strings.Count(config, "    skip_upload: true\n") != 2 || strings.Contains(config, "token:"):
		return ".goreleaser.yaml: the cask and the manifest must both set skip_upload: true and no token"
	case workflowKeys.MatchString(release):
		return "release.yml must not set a workflow-level env: or defaults:, which reach the token steps"
	}
	if problem := preflightJobProblem(release); problem != "" {
		return problem
	}
	if problem := verifyJobProblem(release); problem != "" {
		return problem
	}
	return pushJobProblem(release)
}

// jobBody returns the named job of release.yml, or "" when it has none.
func jobBody(release, name string) string {
	start := strings.Index(release, "\n  "+name+":\n")
	if start < 0 {
		return ""
	}
	job := release[start+1:]
	if end := jobHeader.FindStringIndex(job); end != nil {
		job = job[:end[0]+1]
	}
	return job
}

// preflightJobProblem checks the package-token job (#413): it alone holds the
// preflight step, in the release environment, read-only, with nothing but
// the checkout before it, and the release job waits for it.
func preflightJobProblem(release string) string {
	job := jobBody(release, "package-token")
	if problem := packageJobShapeProblem(job, "package-token"); problem != "" {
		return problem
	}
	switch {
	case !strings.Contains(job, preflightStep):
		return "release.yml: the package-token job has no preflight step holding PACKAGE_REPOS_TOKEN"
	case !strings.Contains(job, "    environment: release\n"):
		return "release.yml: the package-token job does not run in the release environment"
	case !strings.Contains(job, preflightPerms):
		return "release.yml: the package-token job must hold exactly contents: read"
	case strings.Count(job, "      - ") != 3:
		return "release.yml: the package-token job must not run anything but the checkout, the token mint and the preflight"
	case !strings.Contains(job, preflightCheckout):
		return "release.yml: the package-token checkout must set persist-credentials: false"
	case !strings.Contains(jobBody(release, "release"), releaseWait) || strings.Count(release, "wait-job.sh package-token") != 1:
		return "release.yml: the release job must wait for the package-token preflight right after its checkout, before it builds anything"
	case !strings.Contains(release, preflightNeeds):
		return "release.yml: the package-token job must need ancestry, so only a tag on main reaches the token"
	}
	return ""
}

// packageJobShapeProblem refuses a job holding the token that runs anywhere but
// a fresh ubuntu-latest runner, or sets a container, services, a job-level env
// or defaults, any of which could run the token step in another image or
// with an injected shell environment.
func packageJobShapeProblem(job, name string) string {
	if !strings.Contains(job, packageJobRunner) || strings.Count(job, "runs-on:") != 1 {
		return "release.yml: the " + name + " job must run on ubuntu-latest, and only there"
	}
	for _, key := range packageJobKeys {
		if strings.Contains(job, "\n"+key) {
			return "release.yml: the " + name + " job must not set " + strings.TrimSpace(key)
		}
	}
	return ""
}

// pushJobProblem checks the package-repos job: it alone holds the push step,
// in the release environment, after package-verify, read-only, running only
// GitHub's own actions: no goreleaser and no cosign next to the App key.
func pushJobProblem(release string) string {
	job := jobBody(release, "package-repos")
	if job == "" {
		return "release.yml: no package-repos job"
	}
	if problem := packageJobShapeProblem(job, "package-repos"); problem != "" {
		return problem
	}
	wait, mint := strings.Index(job, packageWait), strings.Index(job, mintStep)
	switch {
	case !strings.Contains(job, packageChecksums+mintStep) || strings.Contains(job, "package-checksums"):
		return "release.yml: the package-repos job must take checksums.txt from the published release before the mint, the file package-verify checked"
	case wait < 0 || wait > mint || strings.Count(job, "wait-job.sh") != 1:
		return "release.yml: the package-repos job must wait for package-verify before the mint"
	case !strings.Contains(job, packagePushStep):
		return "release.yml: the package-repos job has no push step holding PACKAGE_REPOS_TOKEN"
	case !strings.Contains(release, packageNeeds+packageIf):
		return "release.yml: the package-repos job must need [ancestry, bench-gate] and skip a prerelease"
	case !strings.Contains(job, "    environment: release\n"):
		return "release.yml: the package-repos job does not run in the release environment"
	case !strings.Contains(job, packagePerms):
		return "release.yml: the package-repos job must hold exactly contents: read and actions: read"
	case !strings.Contains(job, packageCheckout):
		return "release.yml: the package-repos checkout must set persist-credentials: false"
	case strings.Contains(job, "goreleaser") || strings.Contains(job, "release-tools.sh") || strings.Contains(job, "setup-go"):
		return "release.yml: the package-repos job must not run goreleaser or its tools"
	case !onlyGitHubActions(job):
		return "release.yml: the package-repos job must run only GitHub's own actions, pinned by SHA, next to the App key"
	case strings.Contains(job, "cosign"):
		return "release.yml: the package-repos job must not run cosign; package-verify does"
	}
	return ""
}

// onlyGitHubActions reports whether every action job uses is GitHub's own.
func onlyGitHubActions(job string) bool {
	for _, line := range usesLine.FindAllString(job, -1) {
		if !githubAction.MatchString(line) {
			return false
		}
	}
	return true
}

// verifyJobProblem checks the package-verify job (v0.8.1 release pentest P5):
// after the release, read-only and holding no secret, it cosign verify-blobs
// checksums.txt of the published release against the exact release identity;
// package-repos waits for its success before it reads the App key.
func verifyJobProblem(release string) string {
	job := jobBody(release, "package-verify")
	if job == "" {
		return "release.yml: no package-verify job"
	}
	if problem := packageJobShapeProblem(job, "package-verify"); problem != "" {
		return problem
	}
	switch {
	case !strings.Contains(release, verifyNeeds):
		return "release.yml: the package-verify job must need release"
	case strings.Contains(job, "secrets.") || strings.Contains(job, "environment:"):
		return "release.yml: the package-verify job must hold no secret and no environment"
	case !strings.Contains(job, verifyPerms):
		return "release.yml: the package-verify job must hold exactly contents: read"
	case !strings.Contains(job, packageVerifyRun):
		return "release.yml: the package-verify job must cosign verify-blob checksums.txt"
	case !strings.Contains(job, packageIdentity) || strings.Contains(job, "-regexp"):
		return "release.yml: the package-verify verify-blob must name the exact release identity and OIDC issuer"
	}
	return ""
}
