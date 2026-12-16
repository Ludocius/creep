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

// reportJob is the job of weekly.yml (#531) and live-verify.yml (#537) that
// turns a failed scheduled run into a tracking issue.
const reportJob = "report"

// reportIf runs the report only for a scheduled run in which a job failed
// or was canceled, as its timeout-minutes does; always() lets it run after
// a canceled job. A dispatch is watched by whoever started it.
const reportIf = "always() && github.event_name == 'schedule' && " +
	"(contains(needs.*.result, 'failure') || contains(needs.*.result, 'cancelled'))"

// weeklyReportIf adds to reportIf the two tester-digest notes (#598): a
// republished tag of the same Go, or a registry that kept failing, passes
// that job and still reaches the tracking issue.
const weeklyReportIf = "always() && github.event_name == 'schedule' && " +
	"(contains(needs.*.result, 'failure') || contains(needs.*.result, 'cancelled') || " +
	"needs.tester-digest.outputs.status == 'republished' || needs.tester-digest.outputs.status == 'unavailable')"

// reportList is the issue lookup: only open issues the workflow itself
// opened, so an issue anyone else titles the same never takes the comment.
const reportList = `gh issue list --app github-actions --state open`

// reportEnv is the exact env of the report step: the run's own token and
// repository, the run link, the fixed title and each job's result enum.
// Nothing else, so no log, finding or crasher input can reach the issue.
var reportEnv = map[string]string{ //nolint:gosec // G101: workflow expressions, no credential
	"GH_TOKEN":      "${{ github.token }}",
	"GH_REPO":       "${{ github.repository }}",
	"RUN_URL":       "${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}",
	"TITLE":         "Weekly checks failed on main",
	"VULN":          "${{ needs.vuln.result }}",
	"SECRETS":       "${{ needs.secrets.result }}",
	"FUZZ":          "${{ needs.fuzz.result }}",
	"TESTER_DIGEST": "${{ needs.tester-digest.result }}",
	// A fixed word the report maps to a fixed sentence, never echoed (#598).
	"TESTER_DIGEST_STATUS": "${{ needs.tester-digest.outputs.status }}",
	"PERL_SCANNER":         "${{ needs.perl-scanner.result }}",
	"REDACT_BENCH":         "${{ needs.redact-bench.result }}",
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
	problems = append(problems, otherJobProblems("weekly", w.Jobs)...)
	problems = append(problems, reportNeedsProblems(job.Needs, w.Jobs)...)
	if job.If != weeklyReportIf || job.ContinueOnError != nil {
		problems = append(problems, fmt.Sprintf("report job if %v, want exactly %q and no continue-on-error", job.If, weeklyReportIf))
	}
	if len(job.Permissions) != 1 || job.Permissions["issues"] != "write" {
		problems = append(problems, fmt.Sprintf("report job permissions %v, want exactly issues: write", job.Permissions))
	}
	wants := []string{reportList, `[ "$t" = "$TITLE" ]`, `gh issue comment "$number"`, `gh issue create --title "$TITLE"`, "$RUN_URL", "this issue is public", "SECURITY.md", `case "$TESTER_DIGEST_STATUS" in`}
	return append(problems, reportStepProblems(job.Steps, reportEnv, wants)...)
}

// otherJobProblems keeps every job of the named workflow but the report
// read-only.
func otherJobProblems(workflow string, jobs map[string]weeklyJob) []string {
	var problems []string
	for _, name := range slices.Sorted(maps.Keys(jobs)) {
		if name == reportJob {
			continue
		}
		for scope, level := range jobs[name].Permissions {
			if level != "read" {
				problems = append(problems, fmt.Sprintf("%s job %s has %s: %s, only the report job may write", workflow, name, scope, level))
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
// repository code), exactly env, and a script that holds every want and
// only lists, comments on or creates the tracking issue.
func reportStepProblems(steps []ciStep, env map[string]string, wants []string) []string {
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
	if !maps.Equal(s.Env, env) {
		problems = append(problems, fmt.Sprintf("report step env %v, want exactly %v", s.Env, env))
	}
	for _, bad := range reportForbidden {
		if strings.Contains(s.Run, bad) {
			problems = append(problems, fmt.Sprintf("report step run holds %q", bad))
		}
	}
	for _, want := range wants {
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
		needs = "    needs: [vuln, secrets, fuzz, tester-digest, perl-scanner, redact-bench]\n"
		cond  = "    if: " + weeklyReportIf + "\n"
		perms = "    timeout-minutes: 5\n    permissions:\n      issues: write\n"
		step  = "      - name: Open or update the tracking issue\n"
		fuzz  = "          FUZZ: ${{ needs.fuzz.result }}\n"
		comm  = `            gh issue comment "$number" --body "$body"` + "\n"
		vulnP = "    timeout-minutes: 15\n    permissions:\n      contents: read\n    steps:\n      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n        with:\n          persist-credentials: false\n      - uses: actions/setup-go"
	)
	cases := []struct{ name, old, new, want string }{
		{"a job not needed", needs, "    needs: [vuln, secrets]\n", "want every other job"},
		{"tester-digest not needed", needs, "    needs: [vuln, secrets, fuzz, perl-scanner]\n", "want every other job"},
		{"perl-scanner not needed", needs, "    needs: [vuln, secrets, fuzz, tester-digest, redact-bench]\n", "want every other job"},
		{"redact-bench not needed", needs, "    needs: [vuln, secrets, fuzz, tester-digest, perl-scanner]\n", "want every other job"},
		{"redact-bench result dropped", "          REDACT_BENCH: ${{ needs.redact-bench.result }}\n", "", "env"},
		{"perl-scanner result dropped", "          PERL_SCANNER: ${{ needs.perl-scanner.result }}\n", "", "env"},
		{"tester-digest result dropped", "          TESTER_DIGEST: ${{ needs.tester-digest.result }}\n", "", "env"},
		{"tester-digest status dropped", "          TESTER_DIGEST_STATUS: ${{ needs.tester-digest.outputs.status }}\n", "", "env"},
		{"tester-digest notes ignored", cond, "    if: " + reportIf + "\n", "want exactly"},
		{"any tester-digest status reported", cond, strings.Replace(cond, "== 'unavailable'", "!= ''", 1), "want exactly"},
		{"status echoed unchecked", `case "$TESTER_DIGEST_STATUS" in`, `note="$TESTER_DIGEST_STATUS"; case "" in`, `lacks "case`},
		{"one job needed", needs, "    needs: fuzz\n", "want every other job"},
		{"new job not needed", "\n  report:\n", "\n  extra:\n    runs-on: ubuntu-latest\n    permissions:\n      contents: read\n    steps:\n      - run: true\n\n  report:\n", "want every other job"},
		{"runs on success", cond, "    if: always()\n", "want exactly"},
		{"runs on dispatch", cond, strings.Replace(cond, "github.event_name == 'schedule' && ", "", 1), "want exactly"},
		{"misses a timeout", cond, "    if: failure() && github.event_name == 'schedule'\n", "want exactly"},
		{"any author's issue", reportList, "gh issue list --state open", reportList},
		{"title not matched", `[ "$t" = "$TITLE" ]`, `[ -n "$t" ]`, `lacks "[ \"$t\"`},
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

// reportScript writes the report step's script of the workflow file to a
// file, run as GitHub runs a step with no shell set (bash -e).
func reportScript(t *testing.T, workflowFile string) string {
	t.Helper()
	data, err := os.ReadFile(workflowFile)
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

// fakeReportGh plays gh's side of the lookup: issue list prints, as the
// step's --jq does, "number<TAB>title" for each open issue in $FAKE_ISSUES
// (one "number|title|author" line each), keeping only author
// app/github-actions when --app github-actions is passed. GitHub's title
// search is loose, so every title comes back and the script must match it
// exactly. issue list fails when FAKE_LIST_FAILS is set; every other call's
// arguments are logged, one per line, to $FAKE_LOG.
const fakeReportGh = `#!/bin/bash
if [ "$1 $2" = "issue list" ]; then
  [ -z "$FAKE_LIST_FAILS" ] || exit 1
  app=""
  while [ $# -gt 0 ]; do
    [ "$1" = "--app" ] && app="app/$2"
    shift
  done
  while IFS='|' read -r n t a; do
    [ -n "$n" ] || continue
    [ -z "$app" ] || [ "$a" = "$app" ] || continue
    printf '%s\t%s\n' "$n" "$t"
  done <<< "$FAKE_ISSUES"
  exit 0
fi
printf '%s\n' "$@" >> "$FAKE_LOG"
echo ---- >> "$FAKE_LOG"
`

// Protection (#531): the report script comments on the open tracking issue
// the workflow opened, with exactly its title, and opens one otherwise, so
// an issue someone else opened with that title, or a near title, never
// takes the comment; it puts only the run link, the job results and fixed
// text in the body, and fails the job (so the run shows it) when gh cannot
// list the issues, without creating a duplicate. A tester-digest status
// (#598) adds one fixed sentence only for the two known words; any other
// value, such as text smuggled into the output, adds nothing.
func TestWeeklyReportScript(t *testing.T) {
	script := reportScript(t, weeklyWorkflow)
	const (
		title  = "Weekly checks failed on main"
		head   = "The scheduled Weekly run needs attention: https://github.com/o/r/actions/runs/7\n"
		result = "Job results: vuln success, secrets failure, fuzz skipped, tester-digest success, perl-scanner failure, redact-bench skipped."
		tail   = "\nTriage from the run. Do not paste logs, findings or crasher inputs here: this issue is public. " +
			"A secrets, fuzz or perl-scanner failure may be a vulnerability; report it privately (SECURITY.md).\n"
		body        = head + result + tail
		republished = head + result + "\nNote: the golang tag the tester pins was republished for the same Go version; " +
			"update the pin in .claude/agents/tester.md (ADR 0041)." + tail
		unavailable = head + result + "\nNote: Docker Hub kept failing (rate limit, 5xx or timeout), " +
			"so the tester digest was not checked this run." + tail
		bot     = "|app/github-actions\n"
		comment = "issue\ncomment\n12\n--body\n" + body + "----\n"
		create  = "issue\ncreate\n--title\n" + title + "\n--body\n" + body + "----\n"
	)
	cases := []struct {
		name      string
		issues    string
		status    string
		listFails bool
		wantCode  int
		wantLog   string
	}{
		{"own open issue gets a comment", "12|" + title + bot, "", false, 0, comment},
		{"no open issue creates one", "", "", false, 0, create},
		{"someone else's issue is not reused", "5|" + title + "|mallory\n", "", false, 0, create},
		{"near title is not reused", "9|" + title + " (old)" + bot + "8|Re: " + title + bot, "", false, 0, create},
		{"exact title after near and foreign ones", "9|" + title + " (old)" + bot + "5|" + title + "|mallory\n12|" + title + bot, "", false, 0, comment},
		{"list fails", "12|" + title + bot, "", true, 1, ""},
		{"republished note", "12|" + title + bot, "republished", false, 0, "issue\ncomment\n12\n--body\n" + republished + "----\n"},
		{"unavailable note", "", "unavailable", false, 0, "issue\ncreate\n--title\n" + title + "\n--body\n" + unavailable + "----\n"},
		{"ok adds no note", "12|" + title + bot, "ok", false, 0, comment},
		{"unknown status adds no note", "12|" + title + bot, "republished\nsee http://x", false, 0, comment},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := fakes(t, map[string]string{"gh": fakeReportGh})
			log := filepath.Join(t.TempDir(), "gh.log")
			env := map[string]string{
				"FAKE_LOG": log, "FAKE_ISSUES": tc.issues,
				"RUN_URL": "https://github.com/o/r/actions/runs/7", "TITLE": title,
				"VULN": "success", "SECRETS": "failure", "FUZZ": "skipped", "TESTER_DIGEST": "success",
				"TESTER_DIGEST_STATUS": tc.status, "PERL_SCANNER": "failure", "REDACT_BENCH": "skipped",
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
