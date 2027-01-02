package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const repoRoot = "../../.."

func readRepoFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// The check is only a gate when CI runs it on body edits and label changes, lists renames as
// both paths, keeps a read-only job, runs the base commit's rules and the main ruleset requires it.
func TestDocsOnlyJobIsRequired(t *testing.T) {
	wf := readRepoFile(t, ".github/workflows/pr.yml")
	for _, want := range []string{
		"types: [opened, edited, reopened, synchronize, labeled, unlabeled]",
		"\npermissions: {}\n",
		"\n  docs-only:\n    runs-on: ubuntu-latest\n    permissions:\n      contents: read\n    steps:\n",
		"persist-credentials: false",
		"fetch-depth: 0",
		"git diff --no-renames --name-only -z HEAD^1 HEAD",
		`git show HEAD^1:AGENTS.md > "$RUNNER_TEMP/base-agents.md"`,
		`git show HEAD^1:.github/CODEOWNERS > "$RUNNER_TEMP/base-codeowners"`,
		`git log -z --format='%H %P%n%B' HEAD^1..HEAD^2 > "$RUNNER_TEMP/commits"`,
		// The rules run from the base commit's build, not the head's (v0.8.1 P3).
		`git worktree add --detach "$RUNNER_TEMP/base" HEAD^1`,
		"        working-directory: ${{ runner.temp }}/base\n        run: go build -o \"$RUNNER_TEMP/prcheck\" ./internal/tools/prcheck\n",
		`"$RUNNER_TEMP/prcheck" -root . -event "$GITHUB_EVENT_PATH" -files "$RUNNER_TEMP/changed" -commits "$RUNNER_TEMP/commits" -base-agents "$RUNNER_TEMP/base-agents.md" -base-codeowners "$RUNNER_TEMP/base-codeowners"`,
	} {
		if !strings.Contains(wf, want) {
			t.Errorf(".github/workflows/pr.yml lacks %q", want)
		}
	}
	if strings.Contains(wf, "go run ./internal/tools/prcheck") {
		t.Error(".github/workflows/pr.yml runs the pull request's own prcheck; build it from the base commit")
	}
	if !requiredCheck(t, "docs-only") {
		t.Error(".github/rulesets/main.json: docs-only is not a required status check")
	}
}

func requiredCheck(t *testing.T, context string) bool {
	t.Helper()
	var rs struct {
		Rules []struct {
			Type       string `json:"type"`
			Parameters struct {
				Checks []struct{ Context string } `json:"required_status_checks"`
			} `json:"parameters"`
		} `json:"rules"`
	}
	if err := json.Unmarshal([]byte(readRepoFile(t, ".github/rulesets/main.json")), &rs); err != nil {
		t.Fatal(err)
	}
	for _, r := range rs.Rules {
		for _, c := range r.Parameters.Checks {
			if r.Type == "required_status_checks" && c.Context == context {
				return true
			}
		}
	}
	return false
}

// The classification must say what AGENTS.md says: when its docs-only rule
// changes, this test points at policyNames, settingsFiles and docsOnlyReason.
func TestDocsOnlyMatchesAgents(t *testing.T) {
	var rule string
	for _, line := range strings.Split(readRepoFile(t, "AGENTS.md"), "\n") {
		if strings.Contains(line, "Documentation-only changes run only the auditor") {
			rule = line
		}
	}
	for _, want := range []string{
		"only `*.md` files or `docs/`",
		"not code, workflows, settings (including `docs/adr/dependencies.txt`, which `make budget` reads), Makefile, the policy files (AGENTS.md, CLAUDE.md, CONTRIBUTING.md, docs/model-presets.md, docs/releasing.md, PR template, review template), GOVERNANCE.md, SECURITY.md or anything under `docs/adr/`",
		"The required `docs-only` CI check",
	} {
		if !strings.Contains(rule, want) {
			t.Errorf("AGENTS.md docs-only rule changed (lacks %q): update prcheck to match", want)
		}
	}
	if len(policyNames) != 5 || len(policyPaths) != 2 {
		t.Errorf("policyNames has %d entries and policyPaths %d, AGENTS.md names 5 policy files and 2 pages", len(policyNames), len(policyPaths))
	}
	// A moved page must take its entry along, or it loses the protection.
	for name := range policyPaths {
		if !strings.Contains(rule, name) {
			t.Errorf("AGENTS.md docs-only rule does not name the policy page %s", name)
		}
		readRepoFile(t, name)
		if !slices.ContainsFunc(strings.Split(readRepoFile(t, ".github/CODEOWNERS"), "\n"), func(line string) bool {
			f := strings.Fields(line)
			return len(f) >= 2 && f[0] == "/"+name
		}) {
			t.Errorf("CODEOWNERS has no entry of its own for the policy page /%s", name)
		}
	}
	if len(settingsFiles) != 1 || !settingsFiles["docs/adr/dependencies.txt"] {
		t.Errorf("settingsFiles %v differs from the one file AGENTS.md names", settingsFiles)
	}
	if len(ruleNames) != 2 || !ruleNames["governance.md"] || !ruleNames["security.md"] || adrDir != "docs/adr/" {
		t.Errorf("ruleNames %v or adrDir %q differs from AGENTS.md", ruleNames, adrDir)
	}
}

// The loop, the invariants and the conventions must sit outside Current
// state, the one part of AGENTS.md that changes without an ADR (#56).
func TestCurrentStateHoldsNoPolicy(t *testing.T) {
	rest, ok := withoutState(readRepoFile(t, rootAgents))
	if !ok {
		t.Fatalf("AGENTS.md must hold %q exactly once", stateHeading)
	}
	for _, want := range []string{
		"## Invariants", "## Conventions", "## Workflow (spec-driven)", "## Do not read",
		"developer → tester → pentester → auditor", "Changing or removing this loop needs an ADR", "Documentation-only changes run only the auditor",
	} {
		if !strings.Contains(rest, want) {
			t.Errorf("AGENTS.md outside Current state lacks %q", want)
		}
	}
}

// The template's Documentation-only box, once ticked, must be the box
// prcheck looks for; rewording the template must not turn the check off.
func TestTemplateBoxIsRecognized(t *testing.T) {
	for _, line := range strings.Split(readRepoFile(t, ".github/PULL_REQUEST_TEMPLATE.md"), "\n") {
		if strings.HasPrefix(line, "- [ ] ") && docsOnlyClaimed(strings.Replace(line, "[ ]", "[x]", 1)) {
			return
		}
	}
	t.Error("no PR template box is recognized as the Documentation-only box")
}
