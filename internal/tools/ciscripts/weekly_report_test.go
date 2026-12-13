package ciscripts

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// reportJob is the job of weekly.yml that turns a failed scheduled run into
// a tracking issue (#531).
const reportJob = "report"

// reportIf runs the report only for a failed scheduled run: a dispatch is
// watched by whoever started it.
const reportIf = "failure() && github.event_name == 'schedule'"

// reportEnv is the exact env of the report step: the run's own token and
// repository, the run link, the fixed title and each job's result enum.
// Nothing else, so no log, finding or crasher input can reach the issue.
var reportEnv = map[string]string{ //nolint:gosec // G101: workflow expressions, no credential
	"GH_TOKEN": "${{ github.token }}",
	"GH_REPO":  "${{ github.repository }}",
	"RUN_URL":  "${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}",
	"TITLE":    "Weekly checks failed on main",
	"VULN":     "${{ needs.vuln.result }}",
	"SECRETS":  "${{ needs.secrets.result }}",
	"FUZZ":     "${{ needs.fuzz.result }}",
}

// reportForbidden are commands that would read a run's logs or artifacts,
// or reach anything but the issues API, from the job holding issues: write.
var reportForbidden = []string{"gh run", "gh api", "--log", "artifact", "curl", "wget", "${{"}

type weeklyJob struct {
	Needs           any               `yaml:"needs"`
	If              any               `yaml:"if"`
	ContinueOnError any               `yaml:"continue-on-error"`
	Permissions     map[string]string `yaml:"permissions"`
	Steps           []ciStep          `yaml:"steps"`
}

// weeklyReportProblems lists every way weekly.yml strays from the failure
// signal #531 needs: a report job that needs every other job, runs only
// after a failed scheduled run, holds issues: write and nothing else, runs
// no action or repository code, and puts only the run link and the job
// results in the public issue; no other job may write anything.
func weeklyReportProblems(data []byte) []string {
	var w struct {
		Permissions any                  `yaml:"permissions"`
		Jobs        map[string]weeklyJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &w); err != nil {
		return []string{fmt.Sprintf("weekly.yml: %v", err)}
	}
	var problems []string
	if p, ok := w.Permissions.(map[string]any); !ok || len(p) != 0 {
		problems = append(problems, fmt.Sprintf("weekly.yml top-level permissions %v, want {}", w.Permissions))
	}
	job, ok := w.Jobs[reportJob]
	if !ok {
		return append(problems, "weekly.yml has no report job")
	}
	problems = append(problems, otherJobProblems(w.Jobs)...)
	problems = append(problems, reportNeedsProblems(job.Needs, w.Jobs)...)
	if job.If != reportIf || job.ContinueOnError != nil {
		problems = append(problems, fmt.Sprintf("report job if %v, want exactly %q and no continue-on-error", job.If, reportIf))
	}
	if len(job.Permissions) != 1 || job.Permissions["issues"] != "write" {
		problems = append(problems, fmt.Sprintf("report job permissions %v, want exactly issues: write", job.Permissions))
	}
	return append(problems, reportStepProblems(job.Steps)...)
}

// otherJobProblems keeps every job but the report read-only.
func otherJobProblems(jobs map[string]weeklyJob) []string {
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(jobs)) {
		if name == reportJob {
			continue
		}
		for scope, level := range jobs[name].Permissions {
			if level != "read" {
				problems = append(problems, fmt.Sprintf("weekly job %s has %s: %s, only the report job may write", name, scope, level))
			}
		}
	}
	return problems
}

// reportNeedsProblems wants the report to need exactly every other job, so
// a weekly job added later cannot fail without a signal.
func reportNeedsProblems(needs any, jobs map[string]weeklyJob) []string {
	var got []string
	switch n := needs.(type) {
	case string:
		got = []string{n}
	case []any:
		for _, v := range n {
			got = append(got, fmt.Sprint(v))
		}
	}
	sort.Strings(got)
	var want []string
	for name := range jobs {
		if name != reportJob {
			want = append(want, name)
		}
	}
	sort.Strings(want)
	if !slices.Equal(got, want) {
		return []string{fmt.Sprintf("report job needs %v, want every other job %v", got, want)}
	}
	return nil
}

// reportStepProblems wants one run step, no action (so no checkout of
// repository code), exactly reportEnv, and a script that only lists,
// comments on or creates the tracking issue.
func reportStepProblems(steps []ciStep) []string {
	if len(steps) != 1 {
		return []string{fmt.Sprintf("report job has %d steps, want exactly 1", len(steps))}
	}
	s := steps[0]
	var problems []string
	if s.Uses != "" {
		problems = append(problems, "report step uses "+s.Uses+", want no action")
	}
	if s.If != nil || s.ContinueOnError != nil {
		problems = append(problems, "report step sets if or continue-on-error")
	}
	if !maps.Equal(s.Env, reportEnv) {
		problems = append(problems, fmt.Sprintf("report step env %v, want exactly %v", s.Env, reportEnv))
	}
	for _, bad := range reportForbidden {
		if strings.Contains(s.Run, bad) {
			problems = append(problems, fmt.Sprintf("report step run holds %q", bad))
		}
	}
	for _, want := range []string{`gh issue comment "$number"`, `gh issue create --title "$TITLE"`, "$RUN_URL", "this issue is public", "SECURITY.md"} {
		if !strings.Contains(s.Run, want) {
			problems = append(problems, fmt.Sprintf("report step run lacks %q", want))
		}
	}
	return problems
}

// Protection (#531, threat model S5): a failed scheduled Weekly run reaches
// the maintainer as one tracking issue, from a job that needs every weekly
// job, holds only issues: write, runs no action or repository code and
// puts nothing in the public issue but the run link and each job's result;
// every other job stays read-only. The live workflow passes; each broken
// copy fails.
func TestWeeklyReportOpensOneIssueWithoutLogs(t *testing.T) {
	data, err := os.ReadFile(weeklyWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	live := string(data)
	if problems := weeklyReportProblems(data); len(problems) > 0 {
		t.Fatalf("weekly.yml:\n%s", strings.Join(problems, "\n"))
	}
	const (
		needs = "    needs: [vuln, secrets, fuzz]\n"
		cond  = "    if: " + reportIf + "\n"
		perms = "    timeout-minutes: 5\n    permissions:\n      issues: write\n"
		step  = "      - name: Open or update the tracking issue\n"
		fuzz  = "          FUZZ: ${{ needs.fuzz.result }}\n"
		comm  = `            gh issue comment "$number" --body "$body"` + "\n"
		vulnP = "    timeout-minutes: 15\n    permissions:\n      contents: read\n    steps:\n      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n        with:\n          persist-credentials: false\n      - uses: actions/setup-go"
	)
	cases := []struct{ name, old, new, want string }{
		{"a job not needed", needs, "    needs: [vuln, secrets]\n", "want every other job"},
		{"one job needed", needs, "    needs: fuzz\n", "want every other job"},
		{"new job not needed", "\n  report:\n", "\n  extra:\n    runs-on: ubuntu-latest\n    permissions:\n      contents: read\n    steps:\n      - run: true\n\n  report:\n", "want every other job"},
		{"runs on success", cond, "    if: always()\n", "want exactly"},
		{"runs on dispatch", cond, "    if: failure()\n", "want exactly"},
		{"may fail silently", cond, cond + "    continue-on-error: true\n", "no continue-on-error"},
		{"contents write", perms, perms + "      contents: write\n", "exactly issues: write"},
		{"no issues write", perms, strings.Replace(perms, "issues: write", "issues: read", 1), "exactly issues: write"},
		{"other job writes issues", vulnP, strings.Replace(vulnP, "contents: read\n", "contents: read\n      issues: write\n", 1), "only the report job may write"},
		{"top-level write", "permissions: {}\n", "permissions:\n  issues: write\n", "top-level permissions"},
		{"checks out code", step, "      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n" + step, "want exactly 1"},
		{"third-party action", step, step + "        uses: someone/notify@0000000000000000000000000000000000000000\n", "want no action"},
		{"log in env", fuzz, fuzz + "          LOG: ${{ steps.fuzz.outputs.log }}\n", "env"},
		{"result swapped", fuzz, "          FUZZ: ${{ github.event.head_commit.message }}\n", "env"},
		{"log read", comm, "            gh run view \"$GITHUB_RUN_ID\" --log-failed >> body.txt\n" + comm, `"gh run"`},
		{"crasher read", comm, "            gh api repos/x/actions/artifacts\n" + comm, `"gh api"`},
		{"expression in script", comm, "            echo \"${{ needs.fuzz.outputs.crasher }}\"\n" + comm, `"${{"`},
		{"no comment on open issue", comm, "            true\n", `gh issue comment`},
		{"no public warning", "this issue is public", "this issue is open", "this issue is public"},
		{"no report job", "\n  report:\n", "\n  reporter:\n", "no report job"},
		{"not YAML", "jobs:\n", "jobs: [\n", "weekly.yml:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(live, tc.old) {
				t.Fatalf("the live workflow no longer holds %q; update this case", tc.old)
			}
			problems := weeklyReportProblems([]byte(strings.Replace(live, tc.old, tc.new, 1)))
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Fatalf("problems = %q, want one containing %q", problems, tc.want)
			}
		})
	}
}

// reportScript writes the report step's script to a file, run as GitHub runs
// a step with no shell set (bash -e).
func reportScript(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(weeklyWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	var w struct {
		Jobs map[string]weeklyJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	steps := w.Jobs[reportJob].Steps
	if len(steps) != 1 {
		t.Fatalf("report job has %d steps", len(steps))
	}
	path := filepath.Join(t.TempDir(), "report.sh")
	if err := os.WriteFile(path, []byte("set -e\n"+steps[0].Run), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// fakeReportGh answers issue list with $FAKE_OPEN (what gh prints after its
// --jq filter), fails it when FAKE_LIST_FAILS is set, and logs every other
// call's arguments, one per line, to $FAKE_LOG.
const fakeReportGh = `#!/bin/bash
if [ "$1 $2" = "issue list" ]; then
  [ -z "$FAKE_LIST_FAILS" ] || exit 1
  printf '%s\n' "$FAKE_OPEN"
  exit 0
fi
printf '%s\n' "$@" >> "$FAKE_LOG"
echo ---- >> "$FAKE_LOG"
`

// Protection (#531): the report script comments on the open tracking issue
// when there is one, opens one otherwise, puts only the run link, the job
// results and fixed text in the body, and fails the job (so the run shows
// it) when gh cannot list the issues, without creating a duplicate.
func TestWeeklyReportScript(t *testing.T) {
	script := reportScript(t)
	const body = "The scheduled Weekly run failed: https://github.com/o/r/actions/runs/7\n" +
		"Job results: vuln success, secrets failure, fuzz skipped.\n" +
		"Triage from the run. Do not paste logs, findings or crasher inputs here: this issue is public. " +
		"A secrets or fuzz failure may be a vulnerability; report it privately (SECURITY.md).\n"
	cases := []struct {
		name      string
		open      string
		listFails bool
		wantCode  int
		wantLog   string
	}{
		{"open issue gets a comment", "12", false, 0, "issue\ncomment\n12\n--body\n" + body + "----\n"},
		{"no open issue creates one", "", false, 0, "issue\ncreate\n--title\nWeekly checks failed on main\n--body\n" + body + "----\n"},
		{"list fails", "", true, 1, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := fakes(t, map[string]string{"gh": fakeReportGh})
			log := filepath.Join(t.TempDir(), "gh.log")
			env := map[string]string{
				"FAKE_LOG": log, "FAKE_OPEN": tc.open,
				"RUN_URL": "https://github.com/o/r/actions/runs/7", "TITLE": "Weekly checks failed on main",
				"VULN": "success", "SECRETS": "failure", "FUZZ": "skipped",
			}
			if tc.listFails {
				env["FAKE_LIST_FAILS"] = "1"
			}
			r := runBash(t, script, t.TempDir(), bin, env)
			if r.code != tc.wantCode {
				t.Fatalf("exit %d, want %d; output:\n%s", r.code, tc.wantCode, r.out)
			}
			if got := readIfExists(t, log); got != tc.wantLog {
				t.Fatalf("gh calls:\n%s\nwant:\n%s", got, tc.wantLog)
			}
		})
	}
}
