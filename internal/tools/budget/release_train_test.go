package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	trainWorkflow = ".github/workflows/release-train.yml"
	trainVerify   = "        run: |\n          mkdir \"$RUNNER_TEMP/rc\"\n          bash .github/scripts/release-verify.sh \"$VERSION-rc.1\" \"$RUNNER_TEMP/rc\"\n"
	trainNext     = "        run: bash .github/scripts/release-next.sh tag \"$TAG\" \"$SHA\" >> \"$GITHUB_STEP_SUMMARY\"\n"
	trainFinal    = "    needs: plan\n    if: needs.plan.outputs.step == 'final'\n"
	// releaseAppID is the release App (PACKAGE_APP_ID, ADR 0040).
	releaseAppID = 6058294
)

// runExpression finds an expression inside a run: block or line, where its
// value would be shell text; env: is the way in.
var runExpression = regexp.MustCompile(`(?m)^        run: (?:\|\n(?:          .*\n|\n)*?          .*|.*)\$\{\{`)

// yamlComment is a comment line or the comment that ends a line.
var yamlComment = regexp.MustCompile(`(?m)(^|\s)#.*$`)

// onSection is the workflow's on: block; onTrigger one trigger in it.
var (
	onSection = regexp.MustCompile(`(?m)^on:\n((?:  .*\n|\n)*)`)
	onTrigger = regexp.MustCompile(`(?m)^  \S.*$`)
)

// trainTriggers lists the events that start the workflow, one line each.
func trainTriggers(workflow string) []string {
	m := onSection.FindStringSubmatch(workflow)
	if m == nil {
		return nil
	}
	return onTrigger.FindAllString(m[1], -1)
}

// trainProblem says why release-train.yml could do more than read and print,
// or print the final tag's commands before the candidate verified, or "".
func trainProblem(train string) string {
	text := yamlComment.ReplaceAllString(train, "")
	head, jobs, ok := strings.Cut(text, "\njobs:\n")
	switch {
	case !ok || !strings.Contains(head, "\npermissions: {}\n"):
		return "must set permissions: {} and jobs:"
	case !slices.Equal(trainTriggers(text), []string{"  workflow_dispatch:"}):
		return "must start only by a dispatch"
	case workflowKeys.MatchString(text):
		return "must not set a workflow-level env: or defaults:"
	case statusFunction.MatchString(jobs) || strings.Contains(jobs, "continue-on-error"):
		return "a status function or continue-on-error would go on after a failed check"
	case runExpression.MatchString(jobs):
		return "an expression inside run: is shell text; pass it through env:"
	case strings.Contains(jobs, "write"):
		return "no job may hold a write permission"
	case strings.Contains(strings.ToLower(jobs), "secrets") || strings.Contains(jobs, "vars.") || strings.Contains(jobs, "environment:"):
		return "must hold no secret, variable or environment"
	case strings.Contains(jobs, "create-github-app-token"):
		return "must mint no App token"
	}
	verify := jobBody(train, "verify-rc")
	run, next := strings.Index(verify, trainVerify), strings.Index(verify, trainNext)
	if !strings.Contains(verify, trainFinal) || run < 0 || next < run {
		return "the verify-rc job must verify the candidate and only then print the final tag"
	}
	if strings.Count(text, trainNext) != 2 || strings.Count(text, "        if: steps.plan.outputs.step == 'rc'\n") != 1 {
		return "the plan job must print a tag only for the candidate"
	}
	return ""
}

// Protection (#775, #795, ADR 0048): the release train holds nothing that
// could create a tag, a pull request or a release: it starts only by a
// dispatch, reads, and prints the final tag's commands only after the
// published candidate verified.
func TestReleaseTrainWorkflow(t *testing.T) {
	train := strings.ReplaceAll(readRepoFile(t, trainWorkflow), "\r\n", "\n")
	if problem := trainProblem(train); problem != "" {
		t.Fatalf("release-train.yml: %s", problem)
	}
	const planPerms = "      contents: read # tags, releases and main\n"
	tests := []struct{ name, old, repl, want string }{
		{"starts after another run", "on:\n  workflow_dispatch:\n", "on:\n  workflow_run:\n    workflows: [CI]\n  workflow_dispatch:\n", "only by a dispatch"},
		{"starts on a push too", "\non:\n", "\non:\n  push:\n", "only by a dispatch"},
		{"default permissions", "\npermissions: {}\n", "\n", "permissions: {}"},
		{"GITHUB_TOKEN writes", planPerms, "      contents: write\n", "write permission"},
		{"every permission", "    permissions:\n" + planPerms, "    permissions: write-all\n    x:\n", "write permission"},
		{"a secret", "          VERSION: ${{ inputs.version }}\n", "          VERSION: ${{ inputs.version }}\n          K: ${{ secrets.X }}\n", "no secret"},
		{"every secret", "          VERSION: ${{ inputs.version }}\n", "          VERSION: ${{ inputs.version }}\n          K: ${{ toJSON(secrets) }}\n", "no secret"},
		{"an environment", trainFinal, trainFinal + "    environment: release\n", "environment"},
		{"an App token", "      - uses: sigstore/cosign-installer@", "      - uses: actions/create-github-app-token@f418cff399f7aef4c2f0ad47e25ca7a6abbdd6fc\n      - uses: sigstore/cosign-installer@", "no App token"},
		{"final tag without the verification", trainVerify, "        run: true\n", "only then print"},
		{"final tag before the verification", trainVerify, trainNext + "      - run: true\n" + trainVerify, "only then print"},
		{"final tag at another step", trainFinal, "    needs: plan\n", "only then print"},
		{"final tag after a failed check", trainFinal, "    needs: plan\n    if: always()\n", "status function"},
		{"candidate printed at any step", "        if: steps.plan.outputs.step == 'rc'\n", "", "only for the candidate"},
		{"dispatch input as shell text", "-version=\"$VERSION\"", "-version=\"${{ inputs.version }}\"", "inside run:"},
		{"workflow env", "\njobs:\n", "\nenv:\n  BASH_ENV: /tmp/x\n\njobs:\n", "workflow-level"},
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
		return "the release App may create v* tags, on any commit in the repository and so with another release.yml (the probe of #795); ADR 0048 leaves them to the admins"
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

// Protection (#775, #792 P1, #795, ADR 0048): only admins may create v* tags,
// no App.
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
		{"the release App", admin, admin + `, { "actor_id": 6058294, "actor_type": "Integration", "bypass_mode": "always" }`, "leaves them to the admins"},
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
