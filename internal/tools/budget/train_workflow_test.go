package main

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const trainWorkflow = ".github/workflows/release-train.yml"

// The keys release-train.yml may use. A key that is not here, such as
// environment, defaults, shell, container or continue-on-error, fails.
var (
	trainTopKeys  = []string{"jobs", "name", "on", "permissions", "run-name"}
	trainJobKeys  = []string{"if", "needs", "outputs", "permissions", "runs-on", "steps", "timeout-minutes"}
	trainStepKeys = []string{"env", "id", "if", "name", "run", "uses", "with"}
)

// trainExpression is an expression; GitHub expands it anywhere in a value, a
// shell comment included. trainExpressions are the only ones allowed.
var (
	trainExpression  = regexp.MustCompile(`(?s)\$\{\{(.*?)\}\}`)
	trainExpressions = regexp.MustCompile(`^(github\.token|github\.triggering_actor|inputs\.version|runner\.temp|(steps|needs)\.plan\.outputs\.(step|version|tag|sha))$`)
)

// trainStep is what a step does: the action or the command, and when.
type trainStep struct{ when, does string }

const trainNext = `bash .github/scripts/release-next.sh `

// trainSteps are the jobs' only steps, in order. The final tag is printed
// after the verification, in the same job, so a failure stops it.
var trainSteps = map[string][]trainStep{
	"plan": {
		{"", "actions/checkout"},
		{"", "actions/setup-go"},
		{"", `go run ./internal/tools/releasetrain -version="$VERSION" -actor="$ACTOR" -out="$RUNNER_TEMP/README.md"`},
		{"steps.plan.outputs.tag != ''", "bash .github/scripts/tag-ancestry.sh \"$SHA\"\n" +
			"git show \"$SHA:README.md\" > \"$RUNNER_TEMP/announced.md\"\n" +
			"bash .github/scripts/readme-release.sh \"$VERSION\" \"$RUNNER_TEMP/announced.md\"\n"},
		{"steps.plan.outputs.step == 'prep'", "actions/upload-artifact"},
		{"steps.plan.outputs.step == 'prep'", trainNext + `prep "$VERSION" "$SHA" >> "$GITHUB_STEP_SUMMARY"`},
		{"steps.plan.outputs.step == 'rc'", trainNext + `tag "$TAG" "$SHA" >> "$GITHUB_STEP_SUMMARY"`},
	},
	"verify-rc": {
		{"", "actions/checkout"},
		{"", "sigstore/cosign-installer"},
		{"", "mkdir \"$RUNNER_TEMP/rc\"\nbash .github/scripts/release-verify.sh \"$VERSION-rc.1\" \"$RUNNER_TEMP/rc\"\n"},
		{"", trainNext + `tag "$TAG" "$SHA" >> "$GITHUB_STEP_SUMMARY"`},
	},
}

// trainGates are the condition and the needs of each job.
var trainGates = map[string][2]any{"plan": {nil, nil}, "verify-rc": {"needs.plan.outputs.step == 'final'", "plan"}}

// trainEnv is what each variable a step reads may hold.
var trainEnv = map[string][]string{
	"GH_TOKEN": {"${{ github.token }}"},
	"ACTOR":    {"${{ github.triggering_actor }}"},
	"VERSION":  {"${{ inputs.version }}", "${{ steps.plan.outputs.version }}", "${{ needs.plan.outputs.version }}"},
	"TAG":      {"${{ steps.plan.outputs.tag }}", "${{ needs.plan.outputs.tag }}"},
	"SHA":      {"${{ steps.plan.outputs.sha }}", "${{ needs.plan.outputs.sha }}"},
}

type trainMap = map[string]any

// trainProblem says why release-train.yml could do more than read and print,
// or print a tag's commands before its checks passed, or "". It reads the
// parsed YAML, so no spelling, quoting or comment hides a value from it.
func trainProblem(train string) string {
	var w trainMap
	if err := yaml.Unmarshal([]byte(train), &w); err != nil {
		return err.Error()
	}
	if key := otherKey(w, trainTopKeys); key != "" {
		return "must not set " + key
	}
	if on, ok := w["on"].(trainMap); !ok || !slices.Equal(slices.Collect(maps.Keys(on)), []string{"workflow_dispatch"}) {
		return "must start only by a dispatch"
	}
	if p, ok := w["permissions"].(trainMap); !ok || len(p) != 0 {
		return "must set permissions: {}"
	}
	jobs, _ := w["jobs"].(trainMap)
	if len(jobs) != len(trainSteps) {
		return "must have the jobs plan and verify-rc only"
	}
	for name, steps := range trainSteps {
		job, _ := jobs[name].(trainMap)
		if problem := trainJobProblem(job, trainGates[name], steps); problem != "" {
			return "the " + name + " job " + problem
		}
	}
	return ""
}

func trainJobProblem(job trainMap, gate [2]any, want []trainStep) string {
	if key := otherKey(job, trainJobKeys); key != "" {
		return "must not set " + key
	}
	if job["runs-on"] != "ubuntu-latest" || job["if"] != gate[0] || job["needs"] != gate[1] {
		return "must run on ubuntu-latest, only for its step"
	}
	permissions, _ := job["permissions"].(trainMap)
	if len(permissions) == 0 {
		return "must name its permissions"
	}
	for scope, access := range permissions {
		if access != "read" {
			return "must only read, not set " + scope
		}
	}
	if problem := expressionProblem(job); problem != "" {
		return problem
	}
	steps, _ := job["steps"].([]any)
	if len(steps) != len(want) {
		return fmt.Sprintf("has %d steps, want %d", len(steps), len(want))
	}
	for i, s := range steps {
		step, _ := s.(trainMap)
		if problem := trainStepProblem(step, want[i]); problem != "" {
			return fmt.Sprintf("step %d %s", i+1, problem)
		}
	}
	return ""
}

func trainStepProblem(step trainMap, want trainStep) string {
	if key := otherKey(step, trainStepKeys); key != "" {
		return "must not set " + key
	}
	// if: false is a boolean, not the text of a condition.
	when, isText := step["if"].(string)
	if step["if"] != nil && !isText {
		return "must not be switched off"
	}
	run, isRun := step["run"].(string)
	uses, isUses := step["uses"].(string)
	action, _, _ := strings.Cut(uses, "@")
	if when != want.when || isRun == isUses || run+action != want.does {
		return fmt.Sprintf("must be %q when %q", want.does, want.when)
	}
	env, _ := step["env"].(trainMap)
	for name, value := range env {
		if text, _ := value.(string); !slices.Contains(trainEnv[name], text) {
			return "must not set the variable " + name + " to that"
		}
	}
	return ""
}

// expressionProblem refuses an expression that is not on the short list, so
// no secret, variable or event text reaches a step, and any inside run:.
func expressionProblem(v any) string {
	switch v := v.(type) {
	case string:
		for _, m := range trainExpression.FindAllStringSubmatch(v, -1) {
			if !trainExpressions.MatchString(strings.TrimSpace(m[1])) {
				return "must not use the expression " + m[0]
			}
		}
	case []any:
		for _, item := range v {
			if problem := expressionProblem(item); problem != "" {
				return problem
			}
		}
	case trainMap:
		for _, item := range v {
			if problem := expressionProblem(item); problem != "" {
				return problem
			}
		}
	}
	return ""
}

func otherKey(m trainMap, allowed []string) string {
	for key := range m {
		if !slices.Contains(allowed, key) {
			return key
		}
	}
	return ""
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
	tests := []struct{ name, old, repl, want string }{
		{"starts after another run", "\non:\n", "\non:\n  workflow_run:\n    workflows: [CI]\n", "only by a dispatch"},
		{"starts on a push too", "\non:\n", "\non:\n  push:\n", "only by a dispatch"},
		{"default permissions", "\npermissions: {}\n", "\n", "permissions: {}"},
		{"workflow env", "\njobs:\n", "\nenv:\n  BASH_ENV: /tmp/x\njobs:\n", "must not set env"},
		{"another job", "\njobs:\n", "\njobs:\n  x:\n    runs-on: ubuntu-latest\n", "plan and verify-rc only"},
		{"GITHUB_TOKEN writes", planPerms, "      contents: write\n", "must only read"},
		{"write, escaped", planPerms, "      contents: \"wr\\x69te\"\n", "must only read"},
		{"every permission", "    permissions:\n" + planPerms, "    permissions: write-all\n    outputs:\n", "already defined"},
		{"write-all", "    permissions:\n      contents: read # the scripts and the published release\n      attestations: read # the build provenance\n", "    permissions: write-all\n", "must name its permissions"},
		{"an environment", final, final + "    environment: release\n", "must not set environment"},
		{"an environment, quoted", final, final + "    \"environment\": release\n", "must not set environment"},
		{"job defaults", final, final + "    defaults:\n      run:\n        shell: bash -n {0}\n", "must not set defaults"},
		{"a step's shell", verifyRun, verifyRun + "        shell: bash -n {0}\n", "must not set shell"},
		{"verification may fail", verifyRun, verifyRun + "        continue-on-error: true\n", "must not set continue-on-error"},
		{"another runner", final + "    runs-on: ubuntu-latest\n", final + "    runs-on: self-hosted\n", "ubuntu-latest"},
		{"a secret", planEnv, planEnv + "          K: ${{ secrets.X }}\n", "expression ${{ secrets.X }}"},
		{"every secret", planEnv, planEnv + "          K: ${{ toJSON(secrets) }}\n", "must not use the expression"},
		{"a secret after a #", planEnv, planEnv + "          K: \"a # ${{ secrets.X }}\"\n", "expression ${{ secrets.X }}"},
		{"a secret in a shell comment", verify, verify + "          # ${{ secrets.X }}\n", "expression ${{ secrets.X }}"},
		{"an event value in a shell comment", verify, verify + "          # ${{ github.event.inputs.version }}\n", "must not use the expression"},
		{"dispatch input as shell text", "-version=\"$VERSION\"", "-version=\"${{ inputs.version }}\"", "must be"},
		{"a variable for the shell", planEnv, planEnv + "          BASH_ENV: x\n", "variable BASH_ENV"},
		{"tag of the branch", "          SHA: ${{ needs.plan.outputs.sha }}\n", "          SHA: main\n", "variable SHA"},
		{"an App token", "      - uses: sigstore/cosign-installer@", "      - uses: actions/create-github-app-token@", "must be"},
		{"no verification", verify, "", "must be"},
		{"verification skipped", verifyRun, verifyRun + "        if: false\n", "step 3"},
		{"ancestry and README check skipped", ancestry, "        if: false\n", "step 4"},
		{"candidate printed at any step", rc, "", "step 7"},
		{"a second printer", verifyRun, "      - run: bash ./.github/scripts/release-next.sh tag v9.9.9 x\n" + verifyRun, "has 5 steps"},
		{"final tag at another step", final, "", "only for its step"},
		{"final tag after a failed plan", final, "    if: always()\n", "only for its step"},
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
