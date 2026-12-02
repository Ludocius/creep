package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

const (
	checkReadOnly   = "    permissions:\n      contents: read\n"
	checkTagPattern = `grep -Eqx 'v[0-9]{1,4}\.[0-9]{1,4}\.[0-9]{1,4}'`
	// The check runs on every pull request (it is required) and on dispatch.
	checkTrigger = "on:\n  pull_request:\n  workflow_dispatch:\n"
	// The pin check: the exact release identity per owner, then the script's
	// URL and sha256 binding against the verified checksums.txt.
	checkIdentity = "            --certificate-identity \"https://github.com/$owner/creep/.github/workflows/release.yml@refs/tags/$TAG\" \\\n            --certificate-oidc-issuer https://token.actions.githubusercontent.com \\\n"
	checkPins     = "bash \"$PACKAGE_SCRIPT\" --check-pins \"$TAG\" \"${TAG#v}\" dist \"$RUNNER_TEMP/base\""
	// checkBaseFiles hands the pin check the base branch's cask and manifest,
	// so it refuses a downgrade (v0.7 review N1).
	checkBaseFiles = "          for file in Casks/creep.rb bucket/creep.json; do\n            if git cat-file -e \"$base:$file\" 2>/dev/null; then\n              git show \"$base:$file\" > \"$RUNNER_TEMP/base/$file\"\n"
	// The pin check runs the base branch's script (a merge commit's first
	// parent) and fails when the base has none or binds the pins to another
	// URL prefix; the ADR 0040 bootstrap fallback is gone (v0.7 review L2).
	checkBaseScript = "            base=HEAD^1\n          fi\n          script=\"$RUNNER_TEMP/package-repos.sh\"\n          if ! git show \"$base:.github/scripts/package-repos.sh\" > \"$script\"; then\n"
	checkPrefix     = "          if ! grep -qx 'repo=Ludocius/creep' \"$script\" || ! grep -qxF \"downloads=https://github.com/\\$repo/releases/download\" \"$script\"; then\n"
	checkGate       = "    needs: [changed, tag, pins, homebrew, scoop]\n    if: always()\n"
	// checkWatched is every path brew or scoop read, plus this check and the
	// package script (v0.7 release pentest L3).
	checkWatched = `git diff -z --name-only HEAD^1 HEAD | LC_ALL=C grep -zEqx '(Casks|Formula|HomebrewFormula|bucket)/.*|(cmd/)?[^/]*\.rb|cmd/brew-[^/]*|(tap_migrations|cask_renames|formula_renames)\.json|\.github/workflows/package-check\.yml|\.github/scripts/package-repos\.sh'`
	checkExtra   = `git ls-files -z -- Casks Formula HomebrewFormula bucket ':(glob)*.rb' ':(glob)cmd/*.rb' ':(glob)cmd/brew-*' tap_migrations.json cask_renames.json formula_renames.json | LC_ALL=C grep -zvx 'Casks/creep\.rb\|bucket/creep\.json'`
)

// checkFailures are the failing branches of every assertion in
// package-check.yml: each must end its step with exit 1, or a broken install
// passes green.
var checkFailures = []string{
	"if ! printf '%s' \"$TAG\" | " + checkTagPattern + "; then\n            echo \"::error::tag must look like v1.2.3\"\n            exit 1\n",
	"if [ \"$scoop\" != \"$cask\" ]; then\n            echo \"::error::the cask pins $cask and the Scoop manifest pins $scoop\"\n            exit 1\n",
	"if [ \"$got\" != \"creep $TAG\" ]; then\n            echo \"::error::creep version printed '$got', want 'creep $TAG'\"\n            exit 1\n",
	"if ! xattr -p com.apple.quarantine \"$archive\" >/dev/null 2>&1; then\n            echo \"::error::$archive has no com.apple.quarantine, so the postflight goes untested\"\n            exit 1\n",
	"if [ ! -f \"$bin\" ]; then\n            echo \"::error::no staged binary at $bin\"\n            exit 1\n",
	"if xattr -p com.apple.quarantine \"$bin\" >/dev/null 2>&1; then\n            echo \"::error::$bin still has com.apple.quarantine\"\n            exit 1\n",
	"if ($head -ne $env:SCOOP_COMMIT) {\n            Write-Output \"::error::Scoop core is at $head, want $env:SCOOP_COMMIT\"\n            exit 1\n",
	"& $scoop install -u creep/creep\n          if ($LASTEXITCODE -ne 0) { exit 1 }\n",
	"if ($got -ne \"creep $env:TAG\") {\n            Write-Output \"::error::creep version printed '$got', want 'creep $env:TAG'\"\n            exit 1\n",
	"--bundle dist/checksums.txt.sigstore.json dist/checksums.txt; then\n            echo \"::error::checksums.txt of $TAG is not signed by the release workflow\"\n            exit 1\n",
	"if ! " + checkPins + "; then\n            echo \"::error::the cask or the manifest pins something that is not an archive of $TAG, or moves back from the base branch\"\n            exit 1\n",
	"              *)\n                echo \"::error::a package job ended $result\"\n                exit 1\n",
	checkBaseScript + "            echo \"::error::the base branch has no .github/scripts/package-repos.sh to check the pins with\"\n            exit 1\n",
	checkPrefix + "            echo \"::error::the base branch's package script does not bind the pins to https://github.com/Ludocius/creep/releases/download\"\n            exit 1\n",
	"if [ -n \"$extra\" ]; then\n            echo \"::error::only Casks/creep.rb and bucket/creep.json may sit where brew or scoop read: $extra\"\n            exit 1\n",
}

// scoopPin is Scoop core fetched by a full commit SHA, never get.scoop.sh.
var scoopPin = regexp.MustCompile(`\n      SCOOP_COMMIT: [0-9a-f]{40}\n`)

// checkExpression is the only shape a ${{ }} may take in package-check.yml:
// the validated tag as a whole env or output value, or runs-on, so no text
// from the manifests reaches a run: script except through env.
var checkExpression = regexp.MustCompile(`^ +(TAG: \$\{\{ needs\.tag\.outputs\.tag|tag: \$\{\{ steps\.version\.outputs\.tag|manifests: \$\{\{ steps\.diff\.outputs\.manifests|MANIFESTS: \$\{\{ needs\.changed\.outputs\.manifests|RESULTS: \$\{\{ join\(needs\.\*\.result, ' '\)|runs-on: \$\{\{ matrix\.os) \}\}$`)

// Protection (#357, ADR 0033, ADR 0040): the job that installs creep from the
// in-repo cask and manifest holds no secret and only contents: read, so a
// compromised manifest or release asset meets a runner with nothing to steal
// or write; the version the files pin is validated and reaches scripts only
// through env.
func TestPackageCheckReadOnly(t *testing.T) {
	release := strings.ReplaceAll(readRepoFile(t, ".github/workflows/release.yml"), "\r\n", "\n")
	check := strings.ReplaceAll(readRepoFile(t, ".github/workflows/package-check.yml"), "\r\n", "\n")
	if problem := packageCheckProblem(release, check); problem != "" {
		t.Fatal(problem)
	}
	tests := []struct{ name, file, old, repl, want string }{
		{"release calls the check with secrets", "release.yml", "\n  package-repos:\n", "\n  package-check:\n    uses: ./.github/workflows/package-check.yml\n    secrets: inherit\n  package-repos:\n", "release.yml"},
		{"pull_request_target", "package-check.yml", "  pull_request:\n", "  pull_request_target:\n", "pull_request"},
		{"paths filter on the required check", "package-check.yml", checkTrigger, "on:\n  pull_request:\n    paths: [Casks/creep.rb]\n  workflow_dispatch:\n", "pull_request"},
		{"any signer accepted", "package-check.yml", checkIdentity, "            --certificate-identity-regexp \".*\" \\\n            --certificate-oidc-issuer https://token.actions.githubusercontent.com \\\n", "release identity"},
		{"pins not bound to checksums.txt", "package-check.yml", "          if ! " + checkPins, "          if ! true", "check-pins"},
		{"pull request's own script", "package-check.yml", "            base=HEAD^1\n", "            base=HEAD\n", "base branch"},
		{"base script read from the checkout", "package-check.yml", `if ! git show "$base:.github/scripts/package-repos.sh" > "$script"; then`, `if ! cp .github/scripts/package-repos.sh "$script"; then`, "base branch"},
		{"bootstrap fallback to the pull request's script", "package-check.yml", "          echo \"PACKAGE_SCRIPT=$script\"", "          grep -q check_pins \"$script\" || script=.github/scripts/package-repos.sh\n          echo \"PACKAGE_SCRIPT=$script\"", "base branch"},
		{"base script's URL prefix unchecked", "package-check.yml", checkPrefix, "          if false; then\n", "URL prefix"},
		{"base cask and manifest not handed to the pin check", "package-check.yml", checkBaseFiles, "          for file in Casks/creep.rb bucket/creep.json; do\n            if false; then\n              true\n", "downgrade"},
		{"pin check without the base files", "package-check.yml", "dist \"$RUNNER_TEMP/base\"; then", "dist; then", "check-pins"},
		{"path filter quotes non-ASCII names", "package-check.yml", checkWatched, strings.Replace(strings.Replace(checkWatched, "diff -z ", "diff ", 1), "grep -zEqx", "grep -Eqx", 1), "brew or scoop read"},
		{"path filter misses brew commands", "package-check.yml", checkWatched, strings.Replace(checkWatched, "|cmd/brew-[^/]*", "", 1), "brew or scoop read"},
		{"path filter misses another cask", "package-check.yml", checkWatched, `grep -Eqx 'Casks/creep\.rb|bucket/creep\.json|\.github/workflows/package-check\.yml|\.github/scripts/package-repos\.sh'`, "brew or scoop read"},
		{"other files where brew or scoop read", "package-check.yml", checkExtra, "true", "brew or scoop read"},
		{"script path bypassed", "package-check.yml", "if ! " + checkPins, "if ! bash .github/scripts/package-repos.sh --check-pins \"$TAG\" \"${TAG#v}\" dist", "check-pins"},
		{"gate skips on a failure", "package-check.yml", checkGate, "    needs: [changed, tag, pins, homebrew, scoop]\n    if: success()\n", "package-check job"},
		{"gate ignores the pin job", "package-check.yml", checkGate, "    needs: [changed, tag, homebrew, scoop]\n    if: always()\n", "package-check job"},
		{"secret in the check", "package-check.yml", "      HOMEBREW_NO_ANALYTICS: \"1\"\n", "      HOMEBREW_NO_ANALYTICS: \"1\"\n      GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}\n", "secret"},
		{"github token in the check", "package-check.yml", "      HOMEBREW_NO_ANALYTICS: \"1\"\n", "      HOMEBREW_NO_ANALYTICS: \"1\"\n      GH_TOKEN: ${{ github.token }}\n", "secret"},
		{"check job writes", "package-check.yml", "  scoop:\n    needs: tag\n    runs-on: windows-latest\n    timeout-minutes: 20\n    permissions:\n      contents: read\n", "  scoop:\n    needs: tag\n    runs-on: windows-latest\n    timeout-minutes: 20\n    permissions:\n      contents: write\n", "contents: read"},
		{"check job gains a permission", "package-check.yml", "  scoop:\n    needs: tag\n    runs-on: windows-latest\n    timeout-minutes: 20\n    permissions:\n      contents: read\n", "  scoop:\n    needs: tag\n    runs-on: windows-latest\n    timeout-minutes: 20\n    permissions:\n      contents: read\n      id-token: write\n", "contents: read"},
		{"check job without permissions", "package-check.yml", "    timeout-minutes: 5\n    permissions:\n      contents: read\n", "    timeout-minutes: 5\n", "contents: read"},
		{"workflow default permissions", "package-check.yml", "\npermissions: {}\n", "\n", "permissions: {}"},
		{"output in a script", "package-check.yml", `[ "$got" != "creep $TAG" ]`, `[ "$got" != "creep ${{ needs.tag.outputs.tag }}" ]`, "${{"},
		{"tag not validated", "package-check.yml", checkTagPattern, "true", "validate"},
		{"install before validation", "package-check.yml", "  scoop:\n    needs: tag\n", "  scoop:\n", "needs: tag"},
		{"checkout keeps credentials", "package-check.yml", "      - name: Install Scoop core", "      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n      - name: Install Scoop core", "persist-credentials"},
		{"download quarantine not required", "package-check.yml", "          if ! xattr -p com.apple.quarantine \"$archive\" >/dev/null 2>&1; then\n", "          if false; then\n", "exit 1"},
		{"scoop from get.scoop.sh", "package-check.yml", "          git init -q $core\n", "          Invoke-RestMethod -Uri https://get.scoop.sh | Invoke-Expression\n", "Scoop core"},
		{"scoop core by branch", "package-check.yml", "      SCOOP_COMMIT: e6aa3b366bdee8ed138c1e0f7b85192ebdd35d0f\n", "      SCOOP_COMMIT: master\n", "Scoop core"},
		{"scoop self-updates", "package-check.yml", "& $scoop install -u creep/creep", "& $scoop install creep/creep", "exit 1"},
		{"no Intel mac", "package-check.yml", "[macos-latest, macos-15-intel]", "[macos-latest]", "runners"},
		{"quarantine not checked", "package-check.yml", "xattr -p com.apple.quarantine", "true", "quarantine"},
	}
	for i, failure := range checkFailures {
		tests = append(tests, struct{ name, file, old, repl, want string }{
			fmt.Sprintf("assertion %d does not fail", i), "package-check.yml", failure, strings.Replace(failure, "exit 1", "true", 1), "exit 1",
		})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, c := release, check
			target := &c
			if tt.file == "release.yml" {
				target = &r
			}
			if !strings.Contains(*target, tt.old) {
				t.Fatalf("%s lacks %q", tt.file, tt.old)
			}
			*target = strings.Replace(*target, tt.old, tt.repl, 1)
			if problem := packageCheckProblem(r, c); !strings.Contains(problem, tt.want) {
				t.Fatalf("problem %q, want one naming %q", problem, tt.want)
			}
		})
	}
}

// packageCheckProblem says why release.yml or package-check.yml could hand
// the check a secret, let it write, or run an unvalidated tag.
func packageCheckProblem(release, check string) string {
	switch {
	case strings.Contains(release, "package-check.yml") || strings.Contains(release, "secrets: inherit"):
		return "release.yml must not call package-check.yml, which runs on the manifest pull request"
	case !strings.Contains(check, checkTrigger) || strings.Contains(check, "pull_request_target"):
		return "package-check.yml must run on every pull_request, without a paths filter (it is required), never pull_request_target"
	}
	if problem := checkTextProblem(check); problem != "" {
		return problem
	}
	if problem := pinsGateProblem(check); problem != "" {
		return problem
	}
	jobs := len(jobHeader.FindAllString(check, -1))
	switch {
	case !strings.Contains(check, "\npermissions: {}\n"):
		return "package-check.yml must set permissions: {} at the top"
	case jobs != 6 || strings.Count(check, checkReadOnly) != jobs || strings.Count(check, "permissions:") != jobs+1:
		return "package-check.yml: each of its 6 jobs must hold exactly contents: read"
	case !strings.Contains(check, checkTagPattern):
		return "package-check.yml must validate the tag"
	case strings.Count(check, "    needs: tag\n") != 3:
		return "package-check.yml: the pin and install jobs must have needs: tag"
	case !strings.Contains(check, "[macos-latest, macos-15-intel]") || !strings.Contains(check, "runs-on: windows-latest"):
		return "package-check.yml must run on the arm64 and Intel macOS runners and on Windows"
	case !strings.Contains(check, "xattr -p com.apple.quarantine"):
		return "package-check.yml must check the binary for com.apple.quarantine"
	case !scoopPin.MatchString(check) || !strings.Contains(check, "git -C $core fetch -q --depth 1 https://github.com/ScoopInstaller/Scoop.git $env:SCOOP_COMMIT\n") || strings.Contains(check, "get.scoop.sh"):
		return "package-check.yml must fetch Scoop core by a pinned commit, never get.scoop.sh"
	}
	for _, failure := range checkFailures {
		if !strings.Contains(check, failure) {
			return "package-check.yml: an assertion no longer ends its step with exit 1: " + failure
		}
	}
	return ""
}

// checkTextProblem finds secrets, write scopes, uncredentialed checkouts and
// expressions outside the env and runs-on shapes.
func checkTextProblem(check string) string {
	lower := strings.ToLower(check)
	switch {
	case strings.Contains(lower, ": write"):
		return "package-check.yml: every job must hold only contents: read"
	case strings.Contains(lower, "secrets") || strings.Contains(lower, "github.token") || strings.Contains(lower, "token:"):
		return "package-check.yml must name no secret or token"
	case strings.Count(check, "actions/checkout@") != strings.Count(check, "persist-credentials: false"):
		return "package-check.yml: every checkout must set persist-credentials: false"
	}
	for _, line := range strings.Split(check, "\n") {
		if strings.Contains(line, "${{") && !checkExpression.MatchString(line) {
			return "package-check.yml: a ${{ }} may only be a whole env or runs-on value: " + line
		}
	}
	return ""
}

// pinsGateProblem checks that the pin job verifies checksums.txt with the
// exact release identity before binding the pins to it, and that the
// required package-check job needs every other job and fails on any failure.
func pinsGateProblem(check string) string {
	switch {
	case !strings.Contains(check, checkIdentity) || strings.Contains(check, "-regexp"):
		return "package-check.yml: the pin job must verify checksums.txt with the exact release identity and OIDC issuer"
	case !strings.Contains(check, "if ! "+checkPins) || strings.Index(check, checkIdentity) > strings.Index(check, checkPins):
		return "package-check.yml: the pin job must run package-repos.sh --check-pins after verifying checksums.txt"
	case !strings.Contains(check, checkBaseScript) || strings.Count(check, "PACKAGE_SCRIPT") != 2 || strings.Contains(check, "script=.github/"):
		return "package-check.yml: the pin job must take package-repos.sh from the base branch, not the pull request"
	case !strings.Contains(check, checkPrefix):
		return "package-check.yml: the pin job must check the base script's URL prefix"
	case !strings.Contains(check, checkBaseFiles):
		return "package-check.yml: the pin job must hand --check-pins the base branch's cask and manifest, so it refuses a downgrade"
	case !strings.Contains(check, checkWatched) || !strings.Contains(check, `extra="$(`+checkExtra):
		return "package-check.yml must watch, and allow only the two checked files in, every path brew or scoop read"
	case !strings.Contains(check, "\n  package-check:\n"+checkGate):
		return "package-check.yml: the package-check job must need every other job and always run"
	}
	return ""
}

// Protection (ADR 0040): package-check is required, so no manifest change
// reaches main without its pins bound to the signed release.
func TestPackageCheckIsRequired(t *testing.T) {
	if !requiredCheck(t, "package-check") {
		t.Error(".github/rulesets/main.json: package-check is not a required status check")
	}
}

var (
	checkOldOwnerTags = regexp.MustCompile(`(?m)^ +case "\$TAG" in ([^)]*)\) owner=sneakercreepers ;; esac$`)
	installMovedTags  = regexp.MustCompile(`(?m)^moved_tags=\(([^)]*)\)$`)
)

// Fitness (v0.7 review A11): package-check.yml verifies with the old owner's
// identity exactly the releases action/install.sh lists as signed before the
// move (ADR 0040), prereleases aside, which the cask and manifest never pin.
func TestPackageCheckOldOwnerTagsMatchAction(t *testing.T) {
	check := checkOldOwnerTags.FindStringSubmatch(readRepoFile(t, ".github/workflows/package-check.yml"))
	moved := installMovedTags.FindStringSubmatch(readRepoFile(t, "action/install.sh"))
	if check == nil || moved == nil {
		t.Fatal("package-check.yml's old-owner case or action/install.sh's moved_tags not found")
	}
	var want []string
	for _, tag := range strings.Fields(moved[1]) {
		if !strings.Contains(tag, "-") {
			want = append(want, tag)
		}
	}
	if got := strings.Join(strings.Fields(strings.ReplaceAll(check[1], "|", " ")), " "); got != strings.Join(want, " ") {
		t.Errorf("package-check.yml verifies %q with the sneakercreepers identity, want %q from action/install.sh", got, want)
	}
}
