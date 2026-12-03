package releasescripts

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	preflightScript = "../../../.github/scripts/package-token-preflight.sh"
	validToken      = "github_pat_11AAvalidTOKENfortest_0123456789" //nolint:gosec // G101: a fake token the fake gh accepts
	staleToken      = "github_pat_11AAstaleTOKENfortest_9876543210" //nolint:gosec // G101: a fake token the fake gh rejects
	probeCall       = "api --include -X POST repos/Ludocius/creep/pulls --input "
	closeCall       = "api -X PATCH repos/Ludocius/creep/pulls/77 -f state=closed --silent"
	refsCall        = "api --include -X POST repos/Ludocius/creep/git/refs --input "
	deleteCall      = "api -X DELETE repos/Ludocius/creep/git/refs/heads/creep-token-preflight-never-created --silent"
	refsBody        = `{"ref":"refs/heads/creep-token-preflight-never-created","sha":"0000000000000000000000000000000000000000"}` + "\n"
	pullBody        = `{"head":"main","base":"main","title":"creep token preflight (never opened)"}` + "\n"
)

// fakePreflightGH answers like the GitHub API for the token in FAKE_VALID
// and with 401 for any other. The repository read with headers carries
// FAKE_EXPIRY, or a rate-limit 403 when FAKE_REPO is "ratelimit";
// permissions.push is FAKE_PUSH. The branch probe answers FAKE_REFS and the
// pull request probe FAKE_PROBE; both append their request body to
// $GH_LOG.probe. FAKE_PROBE: 422 (default), 422other, 403, 404, 403rate
// (x-ratelimit-remaining: 0), 403secondary, 201 (opens #77), 201nonum (no
// number), 201closefail (closing #77 fails). FAKE_REFS: 422 (default),
// 422other, 403, 404, 403rate, 201 (creates the branch), 201deletefail
// (deleting it fails). Any other call fails.
const fakePreflightGH = `#!/usr/bin/env bash
echo "$*" >> "$GH_LOG"
if [ "${GH_TOKEN:-}" != "${FAKE_VALID:-}" ]; then
  echo '{"message":"Bad credentials","status":"401"}'
  echo "gh: Bad credentials (HTTP 401)" >&2
  exit 1
fi
refuse() { # status headers body
  printf 'HTTP/2.0 %s\r\n%s\r\n%s\n' "$1" "$2" "$3"
  echo "gh: $(echo "$3" | sed 's/.*"message":"\([^"]*\)".*/\1/') (HTTP $1)" >&2
  exit 1
}
case "$*" in
"api --include repos/Ludocius/creep")
  if [ "${FAKE_REPO:-}" = ratelimit ]; then
    refuse 403 $'x-ratelimit-remaining: 0\r\n' '{"message":"API rate limit exceeded for user ID 1."}'
  fi
  printf 'HTTP/2.0 200 OK\r\n'
  if [ -n "${FAKE_EXPIRY:-}" ]; then printf 'Github-Authentication-Token-Expiration: %s\r\n' "$FAKE_EXPIRY"; fi
  printf 'x-ratelimit-remaining: 4999\r\n\r\n{"full_name":"Ludocius/creep"}\n' ;;
"api repos/Ludocius/creep --jq .permissions.push") echo "${FAKE_PUSH:-true}" ;;
"` + refsCall + `"*)
  cat "$7" >> "$GH_LOG.probe"
  ok=$'x-ratelimit-remaining: 4997\r\n'
  case "${FAKE_REFS:-422}" in
  422) refuse 422 "$ok" '{"message":"Object does not exist","status":"422"}' ;;
  422other) refuse 422 "$ok" '{"message":"Reference already exists","status":"422"}' ;;
  403) refuse 403 "$ok" '{"message":"Resource not accessible by personal access token"}' ;;
  404) refuse 404 "$ok" '{"message":"Not Found"}' ;;
  403rate) refuse 403 $'x-ratelimit-remaining: 0\r\n' '{"message":"API rate limit exceeded for user ID 1."}' ;;
  201*) printf 'HTTP/2.0 201 Created\r\n\r\n{"ref":"refs/heads/creep-token-preflight-never-created"}\n' ;;
  esac ;;
"` + deleteCall + `")
  if [ "${FAKE_REFS:-}" = 201deletefail ]; then echo "gh: Server Error (HTTP 502)" >&2; exit 1; fi ;;
"` + probeCall + `"*)
  cat "$7" >> "$GH_LOG.probe"
  ok=$'x-ratelimit-remaining: 4998\r\n'
  case "${FAKE_PROBE:-422}" in
  422) refuse 422 "$ok" '{"message":"Validation Failed","errors":[{"resource":"PullRequest","code":"custom","message":"No commits between main and main"}]}' ;;
  422other) refuse 422 "$ok" '{"message":"Validation Failed","errors":[{"resource":"PullRequest","code":"invalid","field":"base"}]}' ;;
  403) refuse 403 "$ok" '{"message":"Resource not accessible by personal access token"}' ;;
  404) refuse 404 "$ok" '{"message":"Not Found"}' ;;
  403rate) refuse 403 $'x-ratelimit-remaining: 0\r\n' '{"message":"API rate limit exceeded for user ID 1."}' ;;
  403secondary) refuse 403 "$ok" '{"message":"You have exceeded a secondary rate limit. Please wait a few minutes before you try again."}' ;;
  201nonum) printf 'HTTP/2.0 201 Created\r\n\r\n{"state":"open"}\n' ;;
  201*) printf 'HTTP/2.0 201 Created\r\n\r\n{"url":"https://api.github.invalid/pulls/77","number": 77,"state":"open"}\n' ;;
  esac ;;
"` + closeCall + `")
  if [ "${FAKE_PROBE:-}" = 201closefail ]; then echo "gh: Server Error (HTTP 502)" >&2; exit 1; fi ;;
*) echo "unexpected call: $*" >&2; exit 2 ;;
esac
`

func expiresIn(d time.Duration) string {
	return time.Now().UTC().Add(d).Format("2006-01-02 15:04:05 UTC")
}

type preflightCase struct {
	name         string
	arg          string // the tag, or --stdin
	token, stdin string
	expiry       string
	repo         string // FAKE_REPO
	push, probe  string
	refs         string // FAKE_REFS
	code         int
	want         string
	calls        int  // gh calls the script makes
	closes       bool // whether it closes the pull request the probe opened
	deletes      bool // whether it deletes the branch the probe created
}

var later = expiresIn(60 * 24 * time.Hour)

var preflightCases = []preflightCase{
	{name: "valid token", arg: "v0.8.0", token: validToken, expiry: later, want: "it has Contents and Pull requests write", calls: 4},
	{name: "valid token on stdin", arg: "--stdin", stdin: validToken + "\r\n", expiry: later, want: "it has Contents and Pull requests write", calls: 4},
	{name: "expiry with a numeric zone", arg: "v0.8.0", token: validToken, expiry: time.Now().Add(60 * 24 * time.Hour).In(time.FixedZone("", -8*3600)).Format("2006-01-02 15:04:05 -0700"),
		want: "it has Contents and Pull requests write", calls: 4},
	{name: "unreadable expiry", arg: "v0.8.0", token: validToken, expiry: "next Tuesday", code: 1, want: "cannot read the token expiry", calls: 1},
	{name: "stale secret is a 401", arg: "v0.8.0", token: staleToken, code: 1, want: "(HTTP 401)", calls: 1},
	{name: "401 on stdin", arg: "--stdin", stdin: staleToken + "\n", code: 1, want: "(HTTP 401)", calls: 1},
	{name: "rate limit on the repository read", arg: "v0.8.0", token: validToken, repo: "ratelimit", code: 1, want: "rate-limited", calls: 1},
	{name: "token without contents write (403)", arg: "v0.8.0", token: validToken, expiry: later, refs: "403", code: 1,
		want: "lacks Contents write", calls: 3},
	{name: "branch probe 404", arg: "v0.8.0", token: validToken, expiry: later, refs: "404", code: 1,
		want: "lacks Contents write", calls: 3},
	{name: "rate limit on the branch probe", arg: "v0.8.0", token: validToken, expiry: later, refs: "403rate", code: 1,
		want: "rate-limited", calls: 3},
	{name: "branch probe 422 for another reason", arg: "v0.8.0", token: validToken, expiry: later, refs: "422other", code: 1,
		want: "cannot tell whether PACKAGE_REPOS_TOKEN has Contents write", calls: 3},
	{name: "probe created a branch", arg: "v0.8.0", token: validToken, expiry: later, refs: "201", code: 1,
		want: "(now deleted); GitHub no longer refuses it", calls: 4, deletes: true},
	{name: "deleting the created branch fails", arg: "v0.8.0", token: validToken, expiry: later, refs: "201deletefail", code: 1,
		want: "deleting it failed; delete it by hand", calls: 4, deletes: true},
	{name: "token without pull request write (403)", arg: "v0.8.0", token: validToken, expiry: later, probe: "403", code: 1,
		want: "lacks Pull requests write", calls: 4},
	{name: "pull request probe 404", arg: "v0.8.0", token: validToken, expiry: later, probe: "404", code: 1,
		want: "lacks Pull requests write", calls: 4},
	{name: "primary rate limit is not a missing permission", arg: "v0.8.0", token: validToken, expiry: later, probe: "403rate", code: 1,
		want: "rate-limited", calls: 4},
	{name: "secondary rate limit is not a missing permission", arg: "v0.8.0", token: validToken, expiry: later, probe: "403secondary", code: 1,
		want: "rate-limited", calls: 4},
	{name: "422 for another reason", arg: "v0.8.0", token: validToken, expiry: later, probe: "422other", code: 1,
		want: "cannot tell whether", calls: 4},
	{name: "probe opened a pull request", arg: "v0.8.0", token: validToken, expiry: later, probe: "201", code: 1,
		want: "opened pull request #77 from main into main", calls: 5, closes: true},
	{name: "probe opened a pull request without a number", arg: "v0.8.0", token: validToken, expiry: later, probe: "201nonum", code: 1,
		want: "whose number is unknown; close it by hand", calls: 4},
	{name: "closing the opened pull request fails", arg: "v0.8.0", token: validToken, expiry: later, probe: "201closefail", code: 1,
		want: "closing it failed; close it by hand", calls: 5, closes: true},
	{name: "account without write", arg: "v0.8.0", token: validToken, expiry: later, push: "false", code: 1,
		want: "cannot write Ludocius/creep", calls: 2},
	{name: "expires within a day", arg: "v0.8.0", token: validToken, expiry: expiresIn(time.Hour), code: 1, want: "expires within a day", calls: 1},
	{name: "expires soon warns", arg: "v0.8.0", token: validToken, expiry: expiresIn(5 * 24 * time.Hour), want: "rotate it before the next release", calls: 4},
	{name: "no expiry warns", arg: "v0.8.0", token: validToken, want: "has no expiry", calls: 4},
	{name: "classic token refused before any call", arg: "v0.8.0", token: "ghp_classicTOKEN0123456789", code: 1, want: "not a fine-grained"},
	{name: "token with a newline refused", arg: "v0.8.0", token: validToken + "\nx", code: 1, want: "not a fine-grained"},
	{name: "empty stdin", arg: "--stdin", code: 1, want: "no token on stdin"},
	{name: "missing secret fails the release", arg: "v0.8.0", code: 1, want: "is not set in the release environment"},
	{name: "prerelease is not checked", arg: "v0.8.0-rc1", token: staleToken, want: "is a prerelease"},
}

// Protection (#413): the preflight that gates the release fails on a missing
// token, a token GitHub rejects, a token that is not fine-grained or expires
// within a day, a token whose account cannot write the repository and a
// token without Contents write (v0.8 pentest PT8-1) or Pull requests write,
// and says when a rate limit, not the token, stopped it. Its only writes are
// the probes, a branch at the all-zero object and a pull request from main
// into main, which GitHub refuses; if GitHub ever creates either, the script
// deletes the branch or closes the pull request and fails. The token never
// reaches argv, a request body or the output.
func TestPackageTokenPreflight(t *testing.T) {
	for _, tt := range preflightCases {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"FAKE_VALID": validToken, "FAKE_EXPIRY": tt.expiry, "FAKE_REPO": tt.repo, "FAKE_PUSH": tt.push, "FAKE_PROBE": tt.probe, "FAKE_REFS": tt.refs}
			if tt.token != "" {
				env["PACKAGE_REPOS_TOKEN"] = tt.token
			}
			r := runBash(t, preflightScript, fakePreflightGH, tt.stdin, env, tt.arg)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, output %q; want exit %d and %q", r.code, r.out, tt.code, tt.want)
			}
			if got := strings.Count(r.calls, "\n"); got != tt.calls {
				t.Errorf("%d gh calls, want %d:\n%s", got, tt.calls, r.calls)
			}
			if tt.want == "rate-limited" && strings.Contains(r.out, "rotate it") {
				t.Errorf("a rate limit asked for a rotation: %q", r.out)
			}
			checkPreflightWrites(t, r, tt)
			for _, secret := range []string{validToken, staleToken, "TOKEN0123"} {
				if strings.Contains(r.out+r.calls+r.probe, secret) {
					t.Errorf("the token reached the output, gh's argv or the probe body:\n%s\n%s", r.out, r.calls)
				}
			}
		})
	}
}

// checkPreflightWrites fails unless the only writes are the branch probe and
// the main-into-main probe, each when it ran, the delete of a branch the
// first created and the close of a pull request the second opened.
func checkPreflightWrites(t *testing.T, r run, tt preflightCase) {
	t.Helper()
	refsProbed := tt.calls >= 3
	pullProbed := tt.calls >= 4 && tt.refs == ""
	if refsProbed != strings.Contains(r.calls, refsCall) || pullProbed != strings.Contains(r.calls, probeCall) {
		t.Errorf("branch probe %v and pull request probe %v, got calls:\n%s", refsProbed, pullProbed, r.calls)
	}
	if tt.closes != strings.Contains(r.calls, closeCall) || tt.deletes != strings.Contains(r.calls, deleteCall) {
		t.Errorf("close %v and delete %v, got calls:\n%s", tt.closes, tt.deletes, r.calls)
	}
	if tt.deletes {
		checkDeletePath(t, r.calls)
	}
	want := ""
	if refsProbed {
		want += refsBody
	}
	if pullProbed {
		want += pullBody
	}
	if r.probe != want {
		t.Errorf("the probes asked for %q, want %q", r.probe, want)
	}
	rest := strings.ReplaceAll(strings.ReplaceAll(r.calls, closeCall, ""), deleteCall, "")
	probes := strings.Count(rest, probeCall) + strings.Count(rest, refsCall)
	if strings.Count(rest, "-X") != probes || strings.Contains(rest, "graphql") || strings.Contains(rest, "-f ") {
		t.Errorf("the preflight made a write other than the probes:\n%s", r.calls)
	}
}

// checkDeletePath fails unless the delete targets the ref the branch probe
// asked for, through GitHub's DELETE /repos/{owner}/{repo}/git/refs/{ref}
// with {ref} written without its "refs/" prefix (v0.8 review, tester).
func checkDeletePath(t *testing.T, calls string) {
	t.Helper()
	var body struct{ Ref string }
	if err := json.Unmarshal([]byte(refsBody), &body); err != nil {
		t.Fatal(err)
	}
	ref, ok := strings.CutPrefix(body.Ref, "refs/heads/")
	if !ok {
		t.Fatalf("the branch probe asks for %q, not a branch", body.Ref)
	}
	want := "api -X DELETE repos/Ludocius/creep/git/refs/heads/" + ref + " --silent\n"
	for line := range strings.Lines(calls) {
		if strings.Contains(line, "DELETE") && line != want {
			t.Errorf("the delete asked for %q, want %q", line, want)
		}
	}
	if !strings.Contains(calls, want) {
		t.Errorf("no delete of %s in calls:\n%s", body.Ref, calls)
	}
}

// Protection (#413, tester finding 6): the preflight leaves no temporary
// file behind, whether it passes or fails.
func TestPackageTokenPreflightCleansUp(t *testing.T) {
	for _, probe := range []string{"422", "403"} {
		tmp := t.TempDir()
		env := map[string]string{"FAKE_VALID": validToken, "FAKE_EXPIRY": later, "FAKE_PROBE": probe, "TMPDIR": tmp, "PACKAGE_REPOS_TOKEN": validToken}
		runBash(t, preflightScript, fakePreflightGH, "", env, "v0.8.0")
		left, err := os.ReadDir(tmp)
		if err != nil {
			t.Fatal(err)
		}
		if len(left) != 0 {
			t.Errorf("probe %s left %d entries in TMPDIR", probe, len(left))
		}
	}
}
