package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const trainWorkflow = ".github/workflows/release-train.yml"

// trainWant is all release-train.yml may say, without its comments and
// action pins. It only reads, and it prints a tag's commands only after the
// checks before them. A deliberate change of the workflow changes this copy
// too, so a reviewer sees it as a change of what the train may do.
const trainWant = `name: Release train
on:
  workflow_dispatch:
    inputs:
      version:
        description: "Final version to release, such as v0.15.0"
        required: true
        type: string
run-name: ${{ format('Release {0}', inputs.version) }}
permissions: {}
jobs:
  plan:
    runs-on: ubuntu-latest
    timeout-minutes: 15
    permissions:
      contents: read
      issues: read
      pull-requests: read
      actions: read
    outputs:
      step: ${{ steps.plan.outputs.step }}
      version: ${{ steps.plan.outputs.version }}
      tag: ${{ steps.plan.outputs.tag }}
      sha: ${{ steps.plan.outputs.sha }}
    steps:
      - uses: actions/checkout
        with:
          fetch-depth: 0
          persist-credentials: false
      - uses: actions/setup-go
        with:
          go-version-file: go.mod
          cache: false
      - name: Next step of the release
        id: plan
        env:
          GH_TOKEN: ${{ github.token }}
          VERSION: ${{ inputs.version }}
          ACTOR: ${{ github.triggering_actor }}
        run: go run ./internal/tools/releasetrain -version="$VERSION" -actor="$ACTOR" -out="$RUNNER_TEMP/README.md"
      - name: The commit to tag is on main and its README announces the version
        if: steps.plan.outputs.tag != ''
        env:
          VERSION: ${{ steps.plan.outputs.version }}
          SHA: ${{ steps.plan.outputs.sha }}
        run: |
          bash .github/scripts/tag-ancestry.sh "$SHA"
          git show "$SHA:README.md" > "$RUNNER_TEMP/announced.md"
          bash .github/scripts/readme-release.sh "$VERSION" "$RUNNER_TEMP/announced.md"
      - uses: actions/upload-artifact
        if: steps.plan.outputs.step == 'prep'
        with:
          name: release-readme
          path: ${{ runner.temp }}/README.md
          if-no-files-found: error
          retention-days: 7
      - name: How to open the release-prep pull request
        if: steps.plan.outputs.step == 'prep'
        env:
          VERSION: ${{ steps.plan.outputs.version }}
          SHA: ${{ steps.plan.outputs.sha }}
        run: bash .github/scripts/release-next.sh prep "$VERSION" "$SHA" >> "$GITHUB_STEP_SUMMARY"
      - name: How to tag the release candidate
        if: steps.plan.outputs.step == 'rc'
        env:
          TAG: ${{ steps.plan.outputs.tag }}
          SHA: ${{ steps.plan.outputs.sha }}
        run: bash .github/scripts/release-next.sh tag "$TAG" "$SHA" >> "$GITHUB_STEP_SUMMARY"
  verify-rc:
    needs: plan
    if: needs.plan.outputs.step == 'final'
    runs-on: ubuntu-latest
    timeout-minutes: 20
    permissions:
      contents: read
      attestations: read
    steps:
      - uses: actions/checkout
        with:
          persist-credentials: false
      - uses: sigstore/cosign-installer
        with:
          cosign-release: v3.1.4
      - name: Verify the published release candidate like a user
        env:
          GH_TOKEN: ${{ github.token }}
          VERSION: ${{ needs.plan.outputs.version }}
        run: |
          mkdir "$RUNNER_TEMP/rc"
          bash .github/scripts/release-verify.sh "$VERSION-rc.1" "$RUNNER_TEMP/rc"
      - name: How to tag the final version
        env:
          TAG: ${{ needs.plan.outputs.tag }}
          SHA: ${{ needs.plan.outputs.sha }}
        run: bash .github/scripts/release-next.sh tag "$TAG" "$SHA" >> "$GITHUB_STEP_SUMMARY"
`

// trainAction is an action pinned to a commit.
var trainAction = regexp.MustCompile(`^([\w./-]+)@[0-9a-f]{40}$`)

// trainProblem names the first place where release-train.yml says something
// else than trainWant, or "". It compares every parsed value instead of
// looking for bad ones, so a new way to spell one is a difference too.
func trainProblem(train string) string {
	var got, extra, want any
	decoder := yaml.NewDecoder(strings.NewReader(train))
	if err := decoder.Decode(&got); err != nil {
		return err.Error()
	}
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return "has a second document"
	}
	if err := yaml.Unmarshal([]byte(trainWant), &want); err != nil {
		return err.Error()
	}
	return yamlDifference("", got, want)
}

// yamlDifference returns the path of the first difference, or "". A map with
// a key that is not text has another type, and so differs as a whole.
func yamlDifference(path string, got, want any) string {
	switch want := want.(type) {
	case map[string]any:
		got, ok := got.(map[string]any)
		if !ok {
			return path + " is not a map with text keys"
		}
		keys := slices.AppendSeq(slices.Collect(maps.Keys(want)), maps.Keys(got))
		slices.Sort(keys)
		for _, key := range slices.Compact(keys) {
			value, isSet := got[key]
			wanted, isWanted := want[key]
			if isSet != isWanted {
				return fmt.Sprintf("%s.%s is set: %t, want %t", path, key, isSet, isWanted)
			}
			if key == "uses" {
				value = withoutPin(value)
			}
			if problem := yamlDifference(path+"."+key, value, wanted); problem != "" {
				return problem
			}
		}
		return ""
	case []any:
		got, ok := got.([]any)
		if !ok || len(got) != len(want) {
			return fmt.Sprintf("%s is not a list of %d", path, len(want))
		}
		for i := range want {
			if problem := yamlDifference(fmt.Sprintf("%s[%d]", path, i), got[i], want[i]); problem != "" {
				return problem
			}
		}
		return ""
	}
	if !reflect.DeepEqual(got, want) {
		return fmt.Sprintf("%s is %#v, want %#v", path, got, want)
	}
	return ""
}

// withoutPin drops the commit of a pinned action. An action without one stays
// as it is and is reported.
func withoutPin(uses any) any {
	text, _ := uses.(string)
	if m := trainAction.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return fmt.Sprintf("%v (not pinned to a commit)", uses)
}

// Protection (#775, #795, ADR 0048): the release train holds nothing that
// could create a tag, a pull request or a release: it starts only by a
// dispatch, reads, and prints a tag's commands only after its checks, the
// final one only after the published candidate verified.
func TestReleaseTrainWorkflow(t *testing.T) {
	train := strings.ReplaceAll(readRepoFile(t, trainWorkflow), "\r\n", "\n")
	if problem := trainProblem(train); problem != "" {
		t.Fatalf("release-train.yml: %s", problem)
	}
	const (
		planPerms = "      contents: read # tags, releases and main\n"
		planEnv   = "          VERSION: ${{ inputs.version }}\n"
		final     = "    if: needs.plan.outputs.step == 'final'\n"
		verify    = "          bash .github/scripts/release-verify.sh \"$VERSION-rc.1\" \"$RUNNER_TEMP/rc\"\n"
		verifyRun = "      - name: Verify the published release candidate like a user\n"
		ancestry  = "        if: steps.plan.outputs.tag != ''\n"
		rc        = "        if: steps.plan.outputs.step == 'rc'\n"
	)
	const (
		checkout = "        with:\n          persist-credentials: false\n"
		planOut  = "      sha: ${{ steps.plan.outputs.sha }}\n"
	)
	tests := []struct{ name, old, repl, want string }{
		{"starts after another run", "\non:\n", "\non:\n  workflow_run:\n    workflows: [CI]\n", ".on.workflow_run"},
		{"default permissions", "\npermissions: {}\n", "\n", ".permissions"},
		{"workflow env", "\njobs:\n", "\nenv:\n  BASH_ENV: /tmp/x\njobs:\n", ".env"},
		{"another job", "\njobs:\n", "\njobs:\n  x:\n    runs-on: ubuntu-latest\n", ".jobs.x"},
		{"a second document", "\njobs:\n", "\n---\njobs:\n", "second document"},
		{"GITHUB_TOKEN writes", planPerms, "      contents: write\n", ".jobs.plan.permissions.contents"},
		{"write, escaped", planPerms, "      contents: \"wr\\x69te\"\n", ".jobs.plan.permissions.contents"},
		{"an environment", final, final + "    environment: release\n", ".jobs.verify-rc.environment"},
		{"an environment, quoted", final, final + "    \"environment\": release\n", ".jobs.verify-rc.environment"},
		{"job defaults", final, final + "    defaults:\n      run:\n        shell: bash -n {0}\n", ".jobs.verify-rc.defaults"},
		{"another runner", final + "    runs-on: ubuntu-latest\n", final + "    runs-on: self-hosted\n", ".jobs.verify-rc.runs-on"},
		{"final tag at another step", final, "", ".jobs.verify-rc.if"},
		{"final tag after a failed plan", final, "    if: always()\n", ".jobs.verify-rc.if"},
		{"a literal commit to tag", planOut, "      sha: 0123456789012345678901234567890123456789\n", ".jobs.plan.outputs.sha"},
		{"a secret", planEnv, planEnv + "          K: ${{ secrets.X }}\n", ".jobs.plan.steps[2].env.K"},
		{"a secret beside a key that is not text", planEnv, planEnv + "          1: x\n          K: ${{ secrets.X }}\n", ".jobs.plan.steps[2].env is not a map"},
		{"a secret in a shell comment", verify, verify + "          # ${{ secrets.X }}\n", ".jobs.verify-rc.steps[2].run"},
		{"dispatch input as shell text", "-version=\"$VERSION\"", "-version=\"${{ inputs.version }}\"", ".jobs.plan.steps[2].run"},
		{"tag of the branch", "          SHA: ${{ needs.plan.outputs.sha }}\n", "          SHA: main\n", ".jobs.verify-rc.steps[3].env.SHA"},
		{"an App token", "      - uses: sigstore/cosign-installer@", "      - uses: actions/create-github-app-token@", ".jobs.verify-rc.steps[1].uses"},
		{"an action by its tag", "cosign-installer@881c63bd87e38389154debd8331404ce7ca8a3ab", "cosign-installer@v4", "not pinned"},
		{"scripts of another branch", checkout, checkout + "          ref: feat/x\n", ".with.ref"},
		{"scripts of another repository", checkout, checkout + "          repository: someone/creep\n", ".with.repository"},
		{"the token stays in the clone", checkout, "        with:\n          persist-credentials: true\n", ".with.persist-credentials"},
		{"an input named by an expression", checkout, checkout + "          ${{ secrets.X }}: x\n", ".with.${{ secrets.X }}"},
		{"the artifact takes more files", "          path: ${{ runner.temp }}/README.md\n", "          path: /home/runner\n", ".with.path"},
		{"no verification", verify, "", ".jobs.verify-rc.steps[2].run"},
		{"verification skipped", verifyRun, verifyRun + "        if: false\n", ".jobs.verify-rc.steps[2].if"},
		{"verification may fail", verifyRun, verifyRun + "        continue-on-error: true\n", ".jobs.verify-rc.steps[2].continue-on-error"},
		{"verification in another shell", verifyRun, verifyRun + "        shell: bash -n {0}\n", ".jobs.verify-rc.steps[2].shell"},
		{"ancestry and README check skipped", ancestry, "        if: false\n", ".jobs.plan.steps[3].if"},
		{"candidate printed at any step", rc, "", ".jobs.plan.steps[6].if"},
		{"a second printer", verifyRun, "      - run: bash ./.github/scripts/release-next.sh tag v9.9.9 x\n" + verifyRun, ".jobs.verify-rc.steps is not a list of 4"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(train, tt.old) {
				t.Fatalf("release-train.yml lacks %q", tt.old)
			}
			if problem := trainProblem(strings.Replace(train, tt.old, tt.repl, 1)); !strings.Contains(problem, tt.want) {
				t.Fatalf("problem %q, want one naming %q", problem, tt.want)
			}
		})
	}
}
