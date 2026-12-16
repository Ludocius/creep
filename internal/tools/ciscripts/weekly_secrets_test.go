package ciscripts

import (
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const weeklyWorkflow = "../../../.github/workflows/weekly.yml"

// weeklyScanEnv is the exact env of the weekly scan step: the mode comes only
// from the event GitHub sends.
var weeklyScanEnv = map[string]string{"EVENT_NAME": "${{ github.event_name }}"}

type workflow struct {
	On   map[string]any   `yaml:"on"`
	Jobs map[string]ciJob `yaml:"jobs"`
}

// weeklySecretsProblems lists every way the secrets job of weekly.yml strays
// from the scan #524 needs: weekly and on dispatch only, read-only, a full
// checkout of the default branch, the gitleaks release and install step of
// ci.yml's required check, and one run of secrets-scan.sh.
func weeklySecretsProblems(weekly, ci []byte) []string {
	var w, c workflow
	if err := yaml.Unmarshal(weekly, &w); err != nil {
		return []string{fmt.Sprintf("weekly.yml: %v", err)}
	}
	if err := yaml.Unmarshal(ci, &c); err != nil {
		return []string{fmt.Sprintf("ci.yml: %v", err)}
	}
	job, ok := w.Jobs["secrets"]
	if !ok {
		return []string{"weekly.yml has no secrets job"}
	}
	problems := triggerProblems(w.On)
	if job.If != nil || job.ContinueOnError != nil {
		problems = append(problems, "weekly secrets job sets if or continue-on-error, so it can pass without scanning")
	}
	if len(job.Permissions) != 1 || job.Permissions["contents"] != "read" {
		problems = append(problems, fmt.Sprintf("weekly secrets job permissions %v, want exactly contents: read", job.Permissions))
	}
	problems = append(problems, checkoutProblems(job.Steps)...)
	problems = append(problems, checkoutRefProblems(job.Steps)...)
	problems = append(problems, sameGitleaksProblems(job, c.Jobs["secrets"])...)
	return append(problems, scanStepProblems(job.Steps, weeklyScanEnv)...)
}

// triggerProblems wants exactly a schedule and workflow_dispatch: both run
// the default branch's workflow and script, and secrets-scan.sh scans every
// ref only on those events.
func triggerProblems(on map[string]any) []string {
	var keys []string
	for k := range on {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if got := strings.Join(keys, ","); got != "schedule,workflow_dispatch" {
		return []string{fmt.Sprintf("weekly.yml triggers %s, want exactly schedule,workflow_dispatch", got)}
	}
	return nil
}

// checkoutRefProblems refuses a checkout of another ref or repository, whose
// copy of secrets-scan.sh would then run instead of main's.
func checkoutRefProblems(steps []ciStep) []string {
	var problems []string
	for _, s := range steps {
		if !strings.HasPrefix(s.Uses, "actions/checkout@") {
			continue
		}
		for _, k := range []string{"ref", "repository"} {
			if _, ok := s.With[k]; ok {
				problems = append(problems, "weekly secrets checkout sets "+k+", so another copy of the script runs")
			}
		}
	}
	return problems
}

// sameGitleaksProblems wants the gitleaks version, checksum and install step
// of the required secrets check, so both verify the same release.
func sameGitleaksProblems(weekly, ci ciJob) []string {
	var problems []string
	for _, k := range []string{"GITLEAKS_VERSION", "GITLEAKS_SHA256"} {
		if weekly.Env[k] == "" || weekly.Env[k] != ci.Env[k] {
			problems = append(problems, fmt.Sprintf("weekly secrets job %s = %q, want ci.yml's %q", k, weekly.Env[k], ci.Env[k]))
		}
	}
	want, got := installRun(ci.Steps), installRun(weekly.Steps)
	if want == "" || got != want {
		problems = append(problems, "weekly secrets job does not install gitleaks with ci.yml's checked install step")
	}
	return problems
}

func installRun(steps []ciStep) string {
	for _, s := range steps {
		if s.Name == "Install gitleaks" {
			return s.Run
		}
	}
	return ""
}

// Protection (#524, threat model S5): the weekly secrets scan runs only on
// its schedule and on dispatch, so it is main's copy of the workflow and of
// secrets-scan.sh; it checks out the default branch with the full history
// and no stored credentials, holds only contents: read, verifies the same
// pinned gitleaks release as the required check, and runs the script once
// with the event name, which makes it scan every fetched ref. The live
// workflow passes; each broken copy fails.
func TestWeeklySecretsJobScansEveryBranch(t *testing.T) {
	weekly, err := os.ReadFile(weeklyWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	ci, err := os.ReadFile(ciWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	live := string(weekly)
	if problems := weeklySecretsProblems(weekly, ci); len(problems) > 0 {
		t.Fatalf("weekly.yml:\n%s", strings.Join(problems, "\n"))
	}
	const (
		perms    = "  secrets:\n    runs-on: ubuntu-latest\n    timeout-minutes: 15\n    permissions:\n      contents: read\n"
		checkout = "          fetch-depth: 0\n          persist-credentials: false\n      - name: Install gitleaks\n"
		scanStep = "        run: " + scanRun + "\n"
		version  = "      GITLEAKS_VERSION: 8.30.1\n"
		sum      = "      GITLEAKS_SHA256: 551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb\n"
		check    = `| sha256sum -c -`
	)
	cases := []struct{ name, old, new, want string }{
		{"pull request trigger", "  workflow_dispatch:\n", "  workflow_dispatch:\n  pull_request:\n", "want exactly schedule,workflow_dispatch"},
		{"no schedule", "  schedule:\n    - cron: \"17 3 * * 3\"\n    # Monthly: redact-bench runs only on this one.\n    - cron: \"17 4 1 * *\"\n", "", "want exactly schedule,workflow_dispatch"},
		{"write token", perms, strings.Replace(perms, "contents: read", "contents: write", 1), "exactly contents: read"},
		{"issue writes", perms, perms + "      issues: write\n", "exactly contents: read"},
		{"job skipped", perms, strings.Replace(perms, "    runs-on:", "    if: false\n    runs-on:", 1), "if or continue-on-error"},
		{"job may fail", perms, strings.Replace(perms, "    runs-on:", "    continue-on-error: true\n    runs-on:", 1), "if or continue-on-error"},
		{"shallow checkout", checkout, strings.Replace(checkout, "fetch-depth: 0", "fetch-depth: 1", 1), "fetch-depth: 0"},
		{"credentials kept", checkout, strings.Replace(checkout, "persist-credentials: false", "persist-credentials: true", 1), "persist-credentials: false"},
		{"branch checkout", checkout, "          ref: feature\n" + checkout, "sets ref"},
		{"fork checkout", checkout, "          repository: someone/creep\n" + checkout, "sets repository"},
		{"other version", version, "      GITLEAKS_VERSION: 8.30.0\n", "GITLEAKS_VERSION"},
		{"other checksum", sum, strings.Replace(sum, "551f", "0000", 1), "GITLEAKS_SHA256"},
		{"checksum not checked", check, `| cat`, "checked install step"},
		{"mode forced", "          EVENT_NAME: ${{ github.event_name }}\n", "          EVENT_NAME: push\n", "EVENT_NAME"},
		{"scan always passes", scanStep, "        run: " + scanRun + " || true\n", "scan step runs"},
		{"no scan step", scanStep, "        run: echo skipped\n", "want exactly 1"},
		{"no secrets job", "\n  secrets:\n", "\n  secretz:\n", "no secrets job"},
		{"not YAML", "jobs:\n", "jobs: [\n", "weekly.yml:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(live, tc.old) {
				t.Fatalf("the live workflow no longer holds %q; update this case", tc.old)
			}
			problems := weeklySecretsProblems([]byte(strings.Replace(live, tc.old, tc.new, 1)), ci)
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Fatalf("problems = %q, want one containing %q", problems, tc.want)
			}
		})
	}
}
