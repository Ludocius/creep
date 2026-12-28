package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	trainWorkflow = ".github/workflows/release-train.yml"
	trainEnv      = "    environment: release-tag\n"
	trainCheckout = "      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n        with:\n          persist-credentials: false\n"
	// trainMint mints the App token for this repository with Contents write;
	// only the prepare job adds Pull requests write.
	trainMint = "      - name: Mint the release App token\n        id: token\n" +
		"        uses: actions/create-github-app-token@f418cff399f7aef4c2f0ad47e25ca7a6abbdd6fc # v3.4.0\n        with:\n" +
		"          client-id: ${{ vars.RELEASE_APP_ID }}\n          private-key: ${{ secrets.RELEASE_APP_PRIVATE_KEY }}\n" +
		"          owner: ${{ github.repository_owner }}\n          repositories: creep\n          permission-contents: write\n"
	trainPrepMint = trainMint + "          permission-pull-requests: write\n"
	trainReadOnly = "    permissions:\n      contents: read # the script\n    steps:\n"
	trainTagRun   = "          GH_TOKEN: ${{ steps.token.outputs.token }}\n          TAG: ${{ needs.plan.outputs.tag }}\n          SHA: ${{ needs.plan.outputs.sha }}\n" +
		"        run: bash .github/scripts/release-tag.sh \"$TAG\" \"$SHA\"\n"
	// releaseAppID is the release App (PACKAGE_APP_ID, ADR 0040).
	releaseAppID = 6058294
)

// trainJobs are the jobs that hold the App key, with the only needs and
// condition each may have, its mint and its one script.
var trainJobs = []struct{ name, gate, mint, run string }{
	{"prepare", "    needs: plan\n    if: needs.plan.outputs.step == 'prep'\n", trainPrepMint, "        run: bash .github/scripts/release-prep-pr.sh \"$VERSION\" \"$SHA\" prep/README.md\n"},
	{"tag-rc", "    needs: plan\n    if: needs.plan.outputs.step == 'rc'\n", trainMint, trainTagRun},
	{"tag-final", "    needs: [plan, verify-rc]\n    if: needs.plan.outputs.step == 'final'\n", trainMint, trainTagRun},
}

// trainPlanIf lets only a dispatch, or a green push run of this repository's
// ci.yml on main or release.yml on an -rc.1 tag, start the train.
var trainPlanIf = []string{
	"github.event_name == 'workflow_dispatch' ||\n      (github.event.workflow_run.event == 'push' &&\n",
	"github.event.workflow_run.conclusion == 'success' &&\n",
	"github.event.workflow_run.head_repository.full_name == github.repository &&\n",
	"((github.event.workflow_run.path == '.github/workflows/ci.yml' && github.event.workflow_run.head_branch == 'main') ||\n",
	"(github.event.workflow_run.path == '.github/workflows/release.yml' && endsWith(github.event.workflow_run.head_branch, '-rc.1'))))\n",
}

// runExpression finds an expression inside a run: block or line, where its
// value would be shell text; env: is the way in.
var runExpression = regexp.MustCompile(`(?m)^        run: (?:\|\n(?:          .*\n|\n)*?          .*|.*)\$\{\{`)

// trainProblem says why release-train.yml would let its App key, which can
// create v* tags, reach more than its three scripts, or run before the
// checks, or "" when it does neither.
func trainProblem(train string) string {
	_, jobs, ok := strings.Cut(train, "\njobs:\n")
	switch {
	case !ok || !strings.Contains(train, "\npermissions: {}\n"):
		return "must set permissions: {} and jobs:"
	case workflowKeys.MatchString(train):
		return "must not set a workflow-level env: or defaults:, which reach the token steps"
	case statusFunction.MatchString(jobs) || strings.Contains(jobs, "continue-on-error"):
		return "a status function or continue-on-error would run a job after a failed check"
	case runExpression.MatchString(jobs):
		return "an expression inside run: is shell text; pass it through env:"
	case strings.Contains(jobs, ": write\n") && strings.Count(jobs, ": write\n") != strings.Count(jobs, "          permission-"):
		return "no job may give GITHUB_TOKEN a write permission"
	case strings.Contains(strings.ToLower(train), "tojson(secrets") || strings.Contains(train, "secrets["):
		return "must not pass every secret"
	case strings.Count(train, "secrets.") != len(trainJobs) || strings.Count(train, "vars.") != len(trainJobs) ||
		strings.Count(train, "outputs.token }}") != len(trainJobs) || strings.Count(train, "environment:") != len(trainJobs):
		return "the App key, its token and the release-tag environment belong to prepare, tag-rc and tag-final alone"
	}
	plan := jobBody(train, "plan")
	for _, want := range trainPlanIf {
		if !strings.Contains(plan, want) {
			return "the plan job lacks the condition " + strings.TrimSpace(want)
		}
	}
	for _, j := range trainJobs {
		if problem := trainJobProblem(jobBody(train, j.name), j.gate, j.mint, j.run); problem != "" {
			return "the " + j.name + " job " + problem
		}
	}
	return ""
}

func trainJobProblem(job, gate, mint, run string) string {
	if problem := packageJobShapeProblem(job, "x"); problem != "" {
		return "must run on a plain ubuntu-latest runner"
	}
	switch {
	case !strings.Contains(job, gate) || strings.Count(job, "\n    needs:")+strings.Count(job, "\n    if:") != 2:
		return "must run only for its step, after the plan (and tag-final after verify-rc)"
	case !strings.Contains(job, trainEnv) || !strings.Contains(job, trainReadOnly+trainCheckout):
		return "must run in the release-tag environment, read-only, without persisted credentials"
	case !strings.Contains(job, mint+"      - name: "):
		return "must mint a token for this repository with only the permissions its script needs"
	case !strings.HasSuffix(strings.TrimRight(beforeComment(job), "\n")+"\n", run) || strings.Count(job, "run: ") != 1:
		return "must end with its one script"
	case !onlyGitHubActions(job):
		return "must run only GitHub's own actions, pinned by SHA, next to the App key"
	}
	return ""
}

// beforeComment drops the comment lines jobBody keeps from the next job.
func beforeComment(job string) string {
	if i := strings.Index(job, "\n  #"); i >= 0 {
		return job[:i+1]
	}
	return job
}

// Protection (#775, ADR 0048): the key that can create v* tags reaches three
// jobs of release-train.yml, each after the plan job's checks, from main
// only, on a runner that ran nothing but GitHub's own actions; cosign, Go
// and creep run in jobs without it.
func TestReleaseTrainWorkflow(t *testing.T) {
	train := strings.ReplaceAll(readRepoFile(t, trainWorkflow), "\r\n", "\n")
	if problem := trainProblem(train); problem != "" {
		t.Fatalf("release-train.yml: %s", problem)
	}
	cosign := "      - uses: sigstore/cosign-installer@881c63bd87e38389154debd8331404ce7ca8a3ab # v4.1.4\n"
	tests := []struct{ name, old, repl, want string }{
		{"final tag without the verification", "    needs: [plan, verify-rc]\n", "    needs: plan\n", "tag-final job must run only for its step"},
		{"final tag after a failed verification", "    if: needs.plan.outputs.step == 'final'\n    runs-on: ubuntu-latest\n    timeout-minutes: 10\n", "    if: always()\n    runs-on: ubuntu-latest\n    timeout-minutes: 10\n", "status function"},
		{"candidate tagged at any step", "    if: needs.plan.outputs.step == 'rc'\n", "    if: needs.plan.outputs.step != 'none'\n", "tag-rc job must run only for its step"},
		{"tag job without the environment", "    if: needs.plan.outputs.step == 'rc'\n    runs-on: ubuntu-latest\n    timeout-minutes: 10\n" + trainEnv, "    if: needs.plan.outputs.step == 'rc'\n    runs-on: ubuntu-latest\n    timeout-minutes: 10\n", "belong to prepare, tag-rc and tag-final alone"},
		{"key in the verify job", "          cosign-release: v3.1.4\n", "          cosign-release: v3.1.4\n      - run: true\n        env:\n          K: ${{ secrets.RELEASE_APP_PRIVATE_KEY }}\n", "alone"},
		{"cosign next to the key", trainMint + "      - name: Tag the release candidate\n", cosign + trainMint + "      - name: Tag the release candidate\n", "only GitHub's own actions"},
		{"tag token can open pull requests", trainMint + "      - name: Tag the release candidate\n", trainPrepMint + "      - name: Tag the release candidate\n", "tag-rc job must mint"},
		{"token for every repository", "          repositories: creep\n", "", "prepare job must mint"},
		{"tag of the branch, not the commit", "          SHA: ${{ needs.plan.outputs.sha }}\n        run: bash .github/scripts/release-tag.sh", "          SHA: ${{ github.sha }}\n        run: bash .github/scripts/release-tag.sh", "one script"},
		{"second command with the key", "        run: bash .github/scripts/release-prep-pr.sh \"$VERSION\" \"$SHA\" prep/README.md\n", "        run: bash .github/scripts/release-prep-pr.sh \"$VERSION\" \"$SHA\" prep/README.md\n      - run: true\n", "prepare job must end with its one script"},
		{"dispatch input as shell text", "-version=\"$VERSION\"", "-version=\"${{ inputs.version }}\"", "inside run:"},
		{"GITHUB_TOKEN writes", "      actions: read # the ci.yml", "      actions: write\n      x: read # the ci.yml", "write permission"},
		{"pull request CI starts it", "      (github.event.workflow_run.event == 'push' &&\n", "      (true &&\n", "lacks the condition"},
		{"a fork's CI starts it", "      github.event.workflow_run.head_repository.full_name == github.repository &&\n", "", "lacks the condition"},
		{"a failed run starts it", "      github.event.workflow_run.conclusion == 'success' &&\n", "", "lacks the condition"},
		{"workflow env", "\njobs:\n", "\nenv:\n  BASH_ENV: /tmp/x\n\njobs:\n", "workflow-level"},
		{"tag job on another runner", "    if: needs.plan.outputs.step == 'rc'\n    runs-on: ubuntu-latest\n", "    if: needs.plan.outputs.step == 'rc'\n    runs-on: self-hosted\n", "plain ubuntu-latest"},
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

// tagActor is one bypass actor of a ruleset.
type tagActor struct {
	ID   int    `json:"actor_id"`
	Type string `json:"actor_type"`
	Mode string `json:"bypass_mode"`
}

// bypassActors returns the bypass list of an active ruleset.
func bypassActors(ruleset string) ([]tagActor, error) {
	var r struct {
		Enforcement string     `json:"enforcement"`
		Actors      []tagActor `json:"bypass_actors"`
	}
	if err := json.Unmarshal([]byte(ruleset), &r); err != nil {
		return nil, err
	}
	if r.Enforcement != "active" {
		return nil, fmt.Errorf("enforcement %q, want active", r.Enforcement)
	}
	return r.Actors, nil
}

// tagCreatorProblem says why a release-tag-creation ruleset lets anyone but
// the admin role create v* tags, or "".
func tagCreatorProblem(ruleset string) string {
	actors, err := bypassActors(ruleset)
	if err != nil {
		return err.Error()
	}
	if slices.ContainsFunc(actors, func(a tagActor) bool { return a.ID == releaseAppID }) {
		return "the release App may create v* tags; add it only when the four ADR 0048 conditions hold (its permissions, the certificate's environment check, the review coverage check, the probe: CONTRIBUTING.md, #795), and change this test with it"
	}
	if want := []tagActor{{5, "RepositoryRole", "always"}}; !slices.Equal(actors, want) {
		return fmt.Sprintf("bypass actors %v, want the admin role only", actors)
	}
	return tagRuleProblem(ruleset, "creation")
}

// tagMoverProblem says why a release-tags ruleset lets anyone move or delete
// a v* tag, or "".
func tagMoverProblem(ruleset string) string {
	actors, err := bypassActors(ruleset)
	if err != nil {
		return err.Error()
	}
	if len(actors) != 0 {
		return fmt.Sprintf("bypass actors %v, want none", actors)
	}
	return tagRuleProblem(ruleset, "update", "deletion")
}

// tagRuleProblem says why a ruleset would not apply the wanted rules to every
// v* tag, or "": then its bypass list protects nothing.
func tagRuleProblem(ruleset string, want ...string) string {
	var r struct {
		Target     string `json:"target"`
		Conditions struct {
			RefName struct {
				Include []string `json:"include"`
				Exclude []string `json:"exclude"`
			} `json:"ref_name"`
		} `json:"conditions"`
		Rules []struct {
			Type string `json:"type"`
		} `json:"rules"`
	}
	if err := json.Unmarshal([]byte(ruleset), &r); err != nil {
		return err.Error()
	}
	var rules []string
	for _, rule := range r.Rules {
		rules = append(rules, rule.Type)
	}
	for _, rule := range want {
		if !slices.Contains(rules, rule) {
			return fmt.Sprintf("no %s rule", rule)
		}
	}
	refs := r.Conditions.RefName
	switch {
	case r.Target != "tag":
		return fmt.Sprintf("target %q, want tag", r.Target)
	case !slices.Equal(refs.Include, []string{"refs/tags/v*"}):
		return fmt.Sprintf("include %q, want refs/tags/v* only", refs.Include)
	case len(refs.Exclude) != 0:
		return fmt.Sprintf("exclude %q, want none", refs.Exclude)
	}
	return ""
}

// Protection (#775, #792 P1, ADR 0048): only admins may create v* tags until
// the App's conditions hold, only main deploys to the environment that holds
// the App's tag key, and no other workflow names either.
func TestReleaseTagCreators(t *testing.T) {
	creation := readRepoFile(t, ".github/rulesets/release-tag-creation.json")
	if problem := tagCreatorProblem(creation); problem != "" {
		t.Fatalf("release-tag-creation: %s", problem)
	}
	admin := `{ "actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always" }`
	if strings.Count(creation, admin) != 1 {
		t.Fatalf("release-tag-creation.json lacks %s", admin)
	}
	for _, tt := range []struct{ name, old, repl, want string }{
		{"the release App", admin, admin + `, { "actor_id": 6058294, "actor_type": "Integration", "bypass_mode": "always" }`, "four ADR 0048 conditions"},
		{"another App", admin, admin + `, { "actor_id": 7, "actor_type": "Integration", "bypass_mode": "always" }`, "admin role only"},
		{"the write role instead of admin", admin, strings.Replace(admin, "5", "4", 1), "admin role only"},
		{"nobody", admin, "", "admin role only"},
		{"not enforced", `"active"`, `"disabled"`, "enforcement"},
		{"no creation rule", `{ "type": "creation" }`, "", "no creation rule"},
		{"another rule instead of creation", `"type": "creation"`, `"type": "deletion"`, "no creation rule"},
		{"branches, not tags", `"target": "tag"`, `"target": "branch"`, "want tag"},
		{"another pattern", "refs/tags/v*", "refs/tags/x*", "include"},
		{"a second pattern", `"refs/tags/v*"`, `"refs/tags/v*", "refs/tags/x*"`, "include"},
		{"no pattern", `"refs/tags/v*"`, "", "include"},
		{"an excluded tag", `"exclude": []`, `"exclude": ["refs/tags/v0*"]`, "exclude"},
		{"not JSON", "{", "", "invalid character"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(creation, tt.old) {
				t.Fatalf("release-tag-creation.json lacks %q", tt.old)
			}
			if problem := tagCreatorProblem(strings.Replace(creation, tt.old, tt.repl, 1)); !strings.Contains(problem, tt.want) {
				t.Fatalf("problem %q, want one naming %q", problem, tt.want)
			}
		})
	}
	makefile := readRepoFile(t, "Makefile")
	if !slices.Contains(strings.Fields(makeVar(t, makefile, "MAIN_ONLY_ENVS")), "release-tag") {
		t.Error("Makefile: release-tag is not in MAIN_ONLY_ENVS, so make rulesets would not limit it to main")
	}
	workflows, err := filepath.Glob(filepath.Join(repoRoot, ".github", "workflows", "*.y*ml"))
	if err != nil || len(workflows) == 0 {
		t.Fatalf("no workflows found: %v", err)
	}
	for _, path := range workflows {
		if filepath.Base(path) == filepath.Base(trainWorkflow) {
			continue
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: the repository's own workflows
		if err != nil {
			t.Fatal(err)
		}
		if text := string(data); strings.Contains(text, "RELEASE_APP_") || slices.Contains(environmentNames(strings.ReplaceAll(text, "\r\n", "\n")), "release-tag") {
			t.Errorf("%s names the release App's tag key or its environment; only release-train.yml may", filepath.Base(path))
		}
	}
}

// Protection (#775, #792 P5, ADR 0048): nobody, admins included, may move or
// delete a v* tag.
func TestReleaseTagsNeverMove(t *testing.T) {
	tags := readRepoFile(t, ".github/rulesets/release-tags.json")
	if problem := tagMoverProblem(tags); problem != "" {
		t.Fatalf("release-tags: %s", problem)
	}
	for _, tt := range []struct{ name, old, repl, want string }{
		{"an admin bypass", `"bypass_actors": []`, `"bypass_actors": [{ "actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always" }]`, "want none"},
		{"not enforced", `"active"`, `"disabled"`, "enforcement"},
		{"no update rule", `{ "type": "update" },`, "", "no update rule"},
		{"no deletion rule", `{ "type": "deletion" },`, "", "no deletion rule"},
		{"branches, not tags", `"target": "tag"`, `"target": "branch"`, "want tag"},
		{"another pattern", "refs/tags/v*", "refs/tags/x*", "include"},
		{"no pattern", `"refs/tags/v*"`, "", "include"},
		{"an excluded tag", `"exclude": []`, `"exclude": ["refs/tags/v0*"]`, "exclude"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(tags, tt.old) {
				t.Fatalf("release-tags.json lacks %q", tt.old)
			}
			if problem := tagMoverProblem(strings.Replace(tags, tt.old, tt.repl, 1)); !strings.Contains(problem, tt.want) {
				t.Fatalf("problem %q, want one naming %q", problem, tt.want)
			}
		})
	}
}
