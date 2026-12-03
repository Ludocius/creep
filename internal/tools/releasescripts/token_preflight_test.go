package releasescripts

import (
	"strings"
	"testing"
	"time"
)

const (
	preflightScript = "../../../.github/scripts/package-token-preflight.sh"
	validToken      = "github_pat_11AAvalidTOKENfortest_0123456789" //nolint:gosec // G101: a fake token the fake gh accepts
	staleToken      = "github_pat_11AAstaleTOKENfortest_9876543210" //nolint:gosec // G101: a fake token the fake gh rejects
	probeCall       = "api -X POST repos/Ludocius/creep/pulls --input "
	closeCall       = "api -X PATCH repos/Ludocius/creep/pulls/77 -f state=closed --silent"
)

// fakePreflightGH answers like the GitHub API for the token in FAKE_VALID
// and with 401 for any other: the repository read with headers carries
// FAKE_EXPIRY, and permissions.push is FAKE_PUSH. The pull request probe
// answers FAKE_PROBE (422 by default, 403, 404, or 201 opening #77) and
// appends its request body to $GH_LOG.probe. Any other call fails.
const fakePreflightGH = `#!/usr/bin/env bash
echo "$*" >> "$GH_LOG"
if [ "${GH_TOKEN:-}" != "${FAKE_VALID:-}" ]; then
  echo '{"message":"Bad credentials","status":"401"}'
  echo "gh: Bad credentials (HTTP 401)" >&2
  exit 1
fi
case "$*" in
"api --include repos/Ludocius/creep")
  printf 'HTTP/2.0 200 OK\r\n'
  if [ -n "${FAKE_EXPIRY:-}" ]; then printf 'Github-Authentication-Token-Expiration: %s\r\n' "$FAKE_EXPIRY"; fi
  printf '\r\n{"full_name":"Ludocius/creep"}\n' ;;
"api repos/Ludocius/creep --jq .permissions.push") echo "${FAKE_PUSH:-true}" ;;
"` + probeCall + `"*)
  cat "$6" >> "$GH_LOG.probe"
  case "${FAKE_PROBE:-422}" in
  422) echo '{"message":"Validation Failed","errors":[{"resource":"PullRequest","code":"custom","message":"No commits between main and main"}]}'
       echo "gh: Validation Failed (HTTP 422)" >&2; exit 1 ;;
  403) echo '{"message":"Resource not accessible by personal access token"}'
       echo "gh: Resource not accessible by personal access token (HTTP 403)" >&2; exit 1 ;;
  404) echo '{"message":"Not Found"}'; echo "gh: Not Found (HTTP 404)" >&2; exit 1 ;;
  201) echo '{"url":"https://api.github.invalid/pulls/77","number": 77,"state":"open"}' ;;
  esac ;;
"` + closeCall + `") ;;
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
	push, probe  string
	code         int
	want         string
	calls        int  // gh calls the script makes
	closes       bool // whether it closes the pull request the probe opened
}

var later = expiresIn(60 * 24 * time.Hour)

var preflightCases = []preflightCase{
	{name: "valid token", arg: "v0.8.0", token: validToken, expiry: later, want: "it has Pull requests write", calls: 3},
	{name: "valid token on stdin", arg: "--stdin", stdin: validToken + "\r\n", expiry: later, want: "it has Pull requests write", calls: 3},
	{name: "stale secret is a 401", arg: "v0.8.0", token: staleToken, code: 1, want: "(HTTP 401)", calls: 1},
	{name: "401 on stdin", arg: "--stdin", stdin: staleToken + "\n", code: 1, want: "(HTTP 401)", calls: 1},
	{name: "token without pull request write (403)", arg: "v0.8.0", token: validToken, expiry: later, probe: "403", code: 1,
		want: "lacks Pull requests write", calls: 3},
	{name: "pull request probe 404", arg: "v0.8.0", token: validToken, expiry: later, probe: "404", code: 1,
		want: "lacks Pull requests write", calls: 3},
	{name: "probe opened a pull request", arg: "v0.8.0", token: validToken, expiry: later, probe: "201", code: 1,
		want: "opened pull request #77 from main into main", calls: 4, closes: true},
	{name: "account without write", arg: "v0.8.0", token: validToken, expiry: later, push: "false", code: 1,
		want: "cannot write Ludocius/creep", calls: 2},
	{name: "expires within a day", arg: "v0.8.0", token: validToken, expiry: expiresIn(time.Hour), code: 1, want: "expires within a day", calls: 1},
	{name: "expires soon warns", arg: "v0.8.0", token: validToken, expiry: expiresIn(5 * 24 * time.Hour), want: "rotate it before the next release", calls: 3},
	{name: "no expiry warns", arg: "v0.8.0", token: validToken, want: "has no expiry", calls: 3},
	{name: "classic token refused before any call", arg: "v0.8.0", token: "ghp_classicTOKEN0123456789", code: 1, want: "not a fine-grained"},
	{name: "token with a newline refused", arg: "v0.8.0", token: validToken + "\nx", code: 1, want: "not a fine-grained"},
	{name: "empty stdin", arg: "--stdin", code: 1, want: "no token on stdin"},
	{name: "no token in the environment", arg: "v0.8.0", want: "is not set in the release environment"},
	{name: "prerelease is not checked", arg: "v0.8.0-rc1", token: staleToken, want: "is a prerelease"},
}

// Protection (#413): the preflight that gates the release fails on a token
// GitHub rejects, a token that is not fine-grained or expires within a day,
// a token whose account cannot write the repository and a token without
// Pull requests write. Its one write is the probe, a pull request from main
// into main that GitHub refuses; if GitHub ever opens it, the script closes
// it and fails. The token never reaches argv, a request body or the output.
func TestPackageTokenPreflight(t *testing.T) {
	for _, tt := range preflightCases {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"FAKE_VALID": validToken, "FAKE_EXPIRY": tt.expiry, "FAKE_PUSH": tt.push, "FAKE_PROBE": tt.probe}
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
			checkPreflightWrites(t, r, tt.calls >= 3, tt.closes)
			for _, secret := range []string{validToken, staleToken, "TOKEN0123"} {
				if strings.Contains(r.out+r.calls+r.probe, secret) {
					t.Errorf("the token reached the output, gh's argv or the probe body:\n%s\n%s", r.out, r.calls)
				}
			}
		})
	}
}

// checkPreflightWrites fails unless the only writes are the main-into-main
// probe, when it ran, and the close of a pull request it opened.
func checkPreflightWrites(t *testing.T, r run, probed, closes bool) {
	t.Helper()
	if probed != strings.Contains(r.calls, probeCall) || closes != strings.Contains(r.calls, closeCall) {
		t.Errorf("probe %v and close %v, got calls:\n%s", probed, closes, r.calls)
	}
	if probed && r.probe != `{"head":"main","base":"main","title":"creep token preflight (never opened)"}`+"\n" {
		t.Errorf("the probe asked for %q, want a pull request from main into main", r.probe)
	}
	rest := strings.ReplaceAll(r.calls, closeCall, "")
	if strings.Count(rest, "-X") != strings.Count(rest, probeCall) || strings.Contains(rest, "graphql") || strings.Contains(rest, "-f ") {
		t.Errorf("the preflight made a write other than the probe:\n%s", r.calls)
	}
}
