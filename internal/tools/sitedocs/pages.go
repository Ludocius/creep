package sitedocs

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// PagesWorkflow is the workflow that builds and deploys the site.
const PagesWorkflow = ".github/workflows/pages.yml"

// mainOnly is the condition every job that can publish must carry.
const mainOnly = "github.event_name != 'pull_request' && github.ref == 'refs/heads/main'"

// cancelPullRequestsOnly lets a newer pull request build cancel an older one
// while a run on main waits, so a deploy is never cut off halfway.
const cancelPullRequestsOnly = "${{ github.event_name == 'pull_request' }}"

// pagesEnvironment is the main-only environment make repo-settings keeps.
const pagesEnvironment = "github-pages"

var (
	pinnedUse       = regexp.MustCompile(`^[a-z0-9-]+/[a-z0-9._/-]+@[0-9a-f]{40}$`)
	allowedTriggers = []string{"pull_request", "push", "workflow_dispatch"}
	readOnly        = map[string]string{"contents": "read"}
	deployGrant     = map[string]string{"pages": "write", "id-token": "write"}
)

type workflow struct {
	On          map[string]any `yaml:"on"`
	Permissions map[string]any `yaml:"permissions"`
	Concurrency struct {
		Cancel any `yaml:"cancel-in-progress"`
	} `yaml:"concurrency"`
	Jobs map[string]job `yaml:"jobs"`
}

type job struct {
	If          string            `yaml:"if"`
	Environment any               `yaml:"environment"`
	Permissions map[string]string `yaml:"permissions"`
	Steps       []step            `yaml:"steps"`
}

type step struct {
	Uses string         `yaml:"uses"`
	With map[string]any `yaml:"with"`
}

// PagesProblems checks the deploy workflow (threat model S11): no token at
// the top, only pull_request, push to main and dispatch as triggers, a
// read-only token for every job but the one that deploys, which runs only
// on main, holds exactly pages and id-token write and runs only
// deploy-pages; every action pinned by commit SHA, every checkout without
// persisted credentials, no secret at all, the deploy job in the
// github-pages environment, and no run on main canceled by the next.
func PagesProblems(data []byte) []string {
	var wf workflow
	if err := yaml.Unmarshal(data, &wf); err != nil {
		return []string{fmt.Sprintf("%s: %v", PagesWorkflow, err)}
	}
	var problems []string
	if wf.Permissions == nil || len(wf.Permissions) != 0 {
		problems = append(problems, "top-level permissions must be {}")
	}
	if strings.Contains(string(data), "secrets.") {
		problems = append(problems, "the workflow names a secret")
	}
	problems = append(problems, triggerProblems(wf.On)...)
	if c := wf.Concurrency.Cancel; c != nil && c != false && c != cancelPullRequestsOnly {
		problems = append(problems, "concurrency may cancel a deploy on main: cancel-in-progress must be false or "+cancelPullRequestsOnly)
	}
	if len(wf.Jobs) == 0 {
		problems = append(problems, "no jobs")
	}
	for _, name := range slices.Sorted(maps.Keys(wf.Jobs)) {
		problems = append(problems, jobProblems(name, wf.Jobs[name])...)
	}
	return problems
}

func triggerProblems(on map[string]any) []string {
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(on)) {
		if !slices.Contains(allowedTriggers, name) {
			problems = append(problems, fmt.Sprintf("trigger %s is not allowed", name))
		}
	}
	push, _ := on["push"].(map[string]any)
	branches, _ := push["branches"].([]any)
	if len(branches) != 1 || branches[0] != "main" {
		problems = append(problems, "push must run on main only")
	}
	return problems
}

func jobProblems(name string, j job) []string {
	var problems []string
	deploys := j.Permissions["pages"] != "" || j.Permissions["id-token"] != ""
	switch {
	case deploys && !maps.Equal(j.Permissions, deployGrant):
		problems = append(problems, fmt.Sprintf("job %s: a deploy job holds exactly pages: write and id-token: write", name))
	case !deploys && !maps.Equal(j.Permissions, readOnly):
		problems = append(problems, fmt.Sprintf("job %s: permissions must be contents: read", name))
	}
	if deploys && strings.TrimSpace(j.If) != mainOnly {
		problems = append(problems, fmt.Sprintf("job %s: deploys without if: %s", name, mainOnly))
	}
	if deploys && environmentName(j.Environment) != pagesEnvironment {
		problems = append(problems, fmt.Sprintf("job %s: deploys outside the %s environment", name, pagesEnvironment))
	}
	for i, s := range j.Steps {
		problems = append(problems, stepProblems(fmt.Sprintf("job %s step %d", name, i+1), s, deploys)...)
	}
	return problems
}

// environmentName reads a job's environment, written as a name or as a map
// with a name.
func environmentName(env any) string {
	if m, ok := env.(map[string]any); ok {
		env = m["name"]
	}
	name, _ := env.(string)
	return name
}

func stepProblems(at string, s step, deploys bool) []string {
	var problems []string
	if s.Uses != "" && !pinnedUse.MatchString(s.Uses) {
		problems = append(problems, fmt.Sprintf("%s: %s is not pinned by commit SHA", at, s.Uses))
	}
	if strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["persist-credentials"] != false {
		problems = append(problems, at+": checkout must set persist-credentials: false")
	}
	if deploys && !strings.HasPrefix(s.Uses, "actions/deploy-pages@") {
		problems = append(problems, at+": the deploy job runs only actions/deploy-pages")
	}
	return problems
}
