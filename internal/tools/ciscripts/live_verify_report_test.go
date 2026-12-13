package ciscripts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const liveVerifyWorkflow = "../../../.github/workflows/live-verify.yml"

// liveReportEnv is the exact env of live-verify.yml's report step: the
// run's own token and repository, the run link and the fixed title.
var liveReportEnv = map[string]string{ //nolint:gosec // G101: workflow expressions, no credential
	"GH_TOKEN": "${{ github.token }}",
	"GH_REPO":  "${{ github.repository }}",
	"RUN_URL":  "${{ github.server_url }}/${{ github.repository }}/actions/runs/${{ github.run_id }}",
	"TITLE":    "Live verify failed on main",
}

// liveReportProblems lists every way live-verify.yml's report job strays
// from weekly.yml's (#537): it needs every other job, runs after a failed
// or canceled scheduled run, holds issues: write and nothing else, runs no
// action or repository code, reuses only the workflow's own exact-title
// issue and writes only the run link; no other job may write anything.
func liveReportProblems(data []byte) []string {
	var w struct {
		Permissions any                  `yaml:"permissions"`
		Jobs        map[string]weeklyJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &w); err != nil {
		return []string{fmt.Sprintf("live-verify.yml: %v", err)}
	}
	var problems []string
	if p, ok := w.Permissions.(map[string]any); !ok || len(p) != 0 {
		problems = append(problems, fmt.Sprintf("live-verify.yml top-level permissions %v, want {}", w.Permissions))
	}
	job, ok := w.Jobs[reportJob]
	if !ok {
		return append(problems, "live-verify.yml has no report job")
	}
	problems = append(problems, otherJobProblems("live-verify", w.Jobs)...)
	problems = append(problems, reportNeedsProblems(job.Needs, w.Jobs)...)
	if job.If != reportIf || job.ContinueOnError != nil {
		problems = append(problems, fmt.Sprintf("report job if %v, want exactly %q and no continue-on-error", job.If, reportIf))
	}
	if len(job.Permissions) != 1 || job.Permissions["issues"] != "write" {
		problems = append(problems, fmt.Sprintf("report job permissions %v, want exactly issues: write", job.Permissions))
	}
	wants := []string{reportList, `[ "$t" = "$TITLE" ]`, `gh issue comment "$number"`, `gh issue create --title "$TITLE"`, "$RUN_URL"}
	return append(problems, reportStepProblems(job.Steps, liveReportEnv, wants)...)
}

// Protection (#537, threat model S14): a failed or timed-out scheduled live verification
// reaches the maintainer as one tracking issue the workflow opened itself,
// from a job that holds only issues: write and runs no action or
// repository code; the live job stays read-only. The live workflow passes;
// each broken copy fails.
func TestLiveVerifyReportOpensItsOwnIssue(t *testing.T) {
	data, err := os.ReadFile(liveVerifyWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	live := string(data)
	if problems := liveReportProblems(data); len(problems) > 0 {
		t.Fatalf("live-verify.yml:\n%s", strings.Join(problems, "\n"))
	}
	const (
		needs = "    needs: live\n"
		cond  = "    if: " + reportIf + "\n"
		perms = "    timeout-minutes: 5\n    permissions:\n      issues: write\n"
		step  = "      - name: Open or update the tracking issue\n"
		title = "          TITLE: Live verify failed on main\n"
		comm  = `            gh issue comment "$number" --body "$body"` + "\n"
		liveP = "    timeout-minutes: 30\n    permissions:\n      contents: read\n"
	)
	cases := []struct{ name, old, new, want string }{
		{"any author's issue", reportList, "gh issue list --state open", reportList},
		{"title not matched", `[ "$t" = "$TITLE" ]`, `[ -n "$t" ]`, `lacks "[ \"$t\"`},
		{"misses a timeout", cond, "    if: failure() && github.event_name == 'schedule'\n", "want exactly"},
		{"runs on success", cond, "    if: always()\n", "want exactly"},
		{"runs on dispatch", cond, strings.Replace(cond, "github.event_name == 'schedule' && ", "", 1), "want exactly"},
		{"may fail silently", cond, cond + "    continue-on-error: true\n", "no continue-on-error"},
		{"live not needed", needs, "    needs: []\n", "want every other job"},
		{"contents write", perms, perms + "      contents: write\n", "exactly issues: write"},
		{"live job writes issues", liveP, liveP + "      issues: write\n", "only the report job may write"},
		{"top-level write", "permissions: {}\n", "permissions:\n  issues: write\n", "top-level permissions"},
		{"checks out code", step, "      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1\n" + step, "want exactly 1"},
		{"third-party action", step, step + "        uses: someone/notify@0000000000000000000000000000000000000000\n", "want no action"},
		{"title from the event", title, "          TITLE: ${{ github.event.head_commit.message }}\n", "env"},
		{"log read", comm, "            gh run view \"$GITHUB_RUN_ID\" --log-failed >> body.txt\n" + comm, `"gh run"`},
		{"expression in script", comm, "            echo \"${{ github.event.head_commit.message }}\"\n" + comm, `"${{"`},
		{"no comment on open issue", comm, "            true\n", `gh issue comment`},
		{"no report job", "\n  report:\n", "\n  reporter:\n", "no report job"},
		{"not YAML", "jobs:\n", "jobs: [\n", "live-verify.yml:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(live, tc.old) {
				t.Fatalf("the live workflow no longer holds %q; update this case", tc.old)
			}
			problems := liveReportProblems([]byte(strings.Replace(live, tc.old, tc.new, 1)))
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Fatalf("problems = %q, want one containing %q", problems, tc.want)
			}
		})
	}
}

// Protection (#537): the live-verify report script comments on the open
// tracking issue the workflow opened, with exactly its title, and opens one
// otherwise, so an issue someone else opened with that title, or a near
// title, never takes the comment; the body is the run link only, and the
// job fails when gh cannot list the issues, without creating a duplicate.
func TestLiveVerifyReportScript(t *testing.T) {
	script := reportScript(t, liveVerifyWorkflow)
	const (
		title   = "Live verify failed on main"
		body    = "The scheduled live verification failed: https://github.com/o/r/actions/runs/7\n"
		bot     = "|app/github-actions\n"
		comment = "issue\ncomment\n12\n--body\n" + body + "----\n"
		create  = "issue\ncreate\n--title\n" + title + "\n--body\n" + body + "----\n"
	)
	cases := []struct {
		name      string
		issues    string
		listFails bool
		wantCode  int
		wantLog   string
	}{
		{"own open issue gets a comment", "12|" + title + bot, false, 0, comment},
		{"no open issue creates one", "", false, 0, create},
		{"someone else's issue is not reused", "5|" + title + "|mallory\n", false, 0, create},
		{"near title is not reused", "9|" + title + " (old)" + bot + "8|Re: " + title + bot, false, 0, create},
		{"exact title after near and foreign ones", "9|" + title + " (old)" + bot + "5|" + title + "|mallory\n12|" + title + bot, false, 0, comment},
		{"list fails", "12|" + title + bot, true, 1, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := fakes(t, map[string]string{"gh": fakeReportGh})
			log := filepath.Join(t.TempDir(), "gh.log")
			env := map[string]string{
				"FAKE_LOG": log, "FAKE_ISSUES": tc.issues,
				"RUN_URL": "https://github.com/o/r/actions/runs/7", "TITLE": title,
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
