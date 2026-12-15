package releasescripts

import (
	"strings"
	"testing"
)

const waitScript = "../../../.github/scripts/wait-job.sh"

// fakeWaitGH answers each jobs read with the next ;-separated entry of
// FAKE_STATES, repeating the last; the entry "fail" is a failed read.
const fakeWaitGH = `#!/usr/bin/env bash
printf '%s\n' "$*" >> "$GH_LOG"
n="$(wc -l < "$GH_LOG")"
IFS=';' read -ra states <<< "$FAKE_STATES"
i=$((n - 1))
((i < ${#states[@]})) || i=$((${#states[@]} - 1))
if [ "${states[$i]}" = fail ]; then echo "gh: Server Error (HTTP 502)" >&2; exit 1; fi
printf '%b\n' "${states[$i]}"
`

// waitCall is the one read the script may make for the job package-verify.
const waitCall = `api repos/Ludocius/creep/actions/runs/42/jobs?filter=latest&per_page=100 --jq ` +
	`[.jobs[] | select(.name == "package-verify")] | if length == 0 then "missing" elif length > 1 then "ambiguous" ` +
	`else "\(.[0].status) \(.[0].conclusion // "none")" end` + "\n"

type waitCase struct {
	name        string
	args        []string
	states      string
	repo, runID string
	code        int
	want        string
	calls       int
}

var waitCases = []waitCase{
	{name: "already succeeded", states: "completed success", want: "package-verify succeeded", calls: 1},
	{name: "queued, running, then succeeded", states: "queued none;in_progress none;completed success", want: "succeeded", calls: 3},
	{name: "not listed yet, then succeeded", states: "missing;completed success", want: "succeeded", calls: 2},
	{name: "failed read is retried", states: "fail;completed success", want: "succeeded", calls: 2},
	{name: "failed job stops the run", states: "in_progress none;completed failure", code: 1, want: "ended with failure, not success", calls: 2},
	{name: "skipped job is not a success", states: "completed skipped", code: 1, want: "ended with skipped", calls: 1},
	{name: "canceled job is not a success", states: "completed cancelled", code: 1, want: "ended with cancelled", calls: 1}, //nolint:misspell // the jobs API spells the conclusion "cancelled"
	{name: "job that never ends times out", args: []string{"package-verify", "2"}, states: "in_progress none", code: 1, want: "did not succeed within 2s", calls: 3},
	{name: "unreadable jobs time out", args: []string{"package-verify", "2"}, states: "fail", code: 1, want: "last state: unreadable", calls: 3},
	{name: "two jobs with the name", states: "ambiguous", code: 1, want: "more than one job named package-verify", calls: 1},
	{name: "hostile state is escaped", args: []string{"package-verify", "1"}, states: `\e[31m::warning::x`, code: 1, want: "last state: ??31m??warning??x)", calls: 2},
	{name: "quote in the job name", args: []string{`x") or true | ("`, "60"}, code: 2, want: "lowercase job key"},
	{name: "uppercase job name", args: []string{"Package-verify", "60"}, code: 2, want: "lowercase job key"},
	{name: "no job name", args: []string{}, code: 2, want: "lowercase job key"},
	{name: "no time limit", args: []string{"package-verify"}, code: 2, want: "time limit"},
	{name: "zero time limit", args: []string{"package-verify", "0"}, code: 2, want: "time limit"},
	{name: "time limit not a number", args: []string{"package-verify", "1h"}, code: 2, want: "time limit"},
	{name: "run ID not a number", runID: "42;id", code: 2, want: "GITHUB_RUN_ID"},
	{name: "repository not owner/name", repo: "Ludocius/creep/../x", code: 2, want: "GITHUB_REPOSITORY"},
}

// Protection (#685, ADR 0044): with one approval for every job of the
// release environment, wait-job.sh is what keeps the release from building
// before the package-token preflight succeeded (#413) and the App key from
// being read before package-verify succeeded (v0.8.1 release pentest P5). It
// passes only on a success of exactly one job by that name in this run;
// failure, skipped, canceled, two jobs or no success in time fail. Bad
// arguments fail before any read, the job name cannot change the query, and
// a hostile state never reaches the log as a workflow command.
func TestWaitJobPassesOnlyOnSuccess(t *testing.T) {
	for _, tt := range waitCases {
		t.Run(tt.name, func(t *testing.T) {
			args := tt.args
			if args == nil {
				args = []string{"package-verify", "60"}
			}
			env := map[string]string{"FAKE_STATES": tt.states, "WAIT_JOB_INTERVAL": "1",
				"GITHUB_REPOSITORY": "Ludocius/creep", "GITHUB_RUN_ID": "42"}
			if tt.repo != "" {
				env["GITHUB_REPOSITORY"] = tt.repo
			}
			if tt.runID != "" {
				env["GITHUB_RUN_ID"] = tt.runID
			}
			r := runBash(t, waitScript, fakeWaitGH, "", env, args...)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, output %q; want exit %d and %q", r.code, r.out, tt.code, tt.want)
			}
			if got := strings.Count(r.calls, "\n"); got != tt.calls {
				t.Fatalf("%d gh calls, want %d:\n%s", got, tt.calls, r.calls)
			}
			if tt.calls > 0 && r.calls != strings.Repeat(waitCall, tt.calls) {
				t.Errorf("gh calls\n%s\nwant each to be\n%s", r.calls, waitCall)
			}
			if strings.Contains(r.out, "\x1b") || strings.Contains(r.out, "::warning::") {
				t.Errorf("a hostile state reached the log: %q", r.out)
			}
		})
	}
}
