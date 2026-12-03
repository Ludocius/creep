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
)

// fakePreflightGH answers like the GitHub API for the token in FAKE_VALID
// and with 401 for any other: the repository read with headers carries
// FAKE_EXPIRY, and permissions.push is FAKE_PUSH. Any other call, a write
// among them, is unexpected and fails.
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
	push         string
	code         int
	want         string
	calls        int // gh calls the script makes
}

var preflightCases = []preflightCase{
	{name: "valid token", arg: "v0.8.0", token: validToken, expiry: expiresIn(60 * 24 * time.Hour), code: 0, want: "authenticates", calls: 2},
	{name: "valid token on stdin", arg: "--stdin", stdin: validToken + "\r\n", expiry: expiresIn(60 * 24 * time.Hour), want: "authenticates", calls: 2},
	{name: "stale secret is a 401", arg: "v0.8.0", token: staleToken, code: 1, want: "(HTTP 401)", calls: 1},
	{name: "401 on stdin", arg: "--stdin", stdin: staleToken + "\n", code: 1, want: "(HTTP 401)", calls: 1},
	{name: "account without write", arg: "v0.8.0", token: validToken, expiry: expiresIn(60 * 24 * time.Hour), push: "false", code: 1,
		want: "cannot write Ludocius/creep", calls: 2},
	{name: "expires within a day", arg: "v0.8.0", token: validToken, expiry: expiresIn(time.Hour), code: 1, want: "expires within a day", calls: 1},
	{name: "expires soon warns", arg: "v0.8.0", token: validToken, expiry: expiresIn(5 * 24 * time.Hour), want: "rotate it before the next release", calls: 2},
	{name: "no expiry warns", arg: "v0.8.0", token: validToken, want: "has no expiry", calls: 2},
	{name: "classic token refused before any call", arg: "v0.8.0", token: "ghp_classicTOKEN0123456789", code: 1, want: "not a fine-grained"},
	{name: "token with a newline refused", arg: "v0.8.0", token: validToken + "\nx", code: 1, want: "not a fine-grained"},
	{name: "empty stdin", arg: "--stdin", code: 1, want: "no token on stdin"},
	{name: "no token in the environment", arg: "v0.8.0", want: "is not set in the release environment"},
	{name: "prerelease is not checked", arg: "v0.8.0-rc1", token: staleToken, want: "is a prerelease"},
}

// Protection (#413): the preflight that gates the release fails on a token
// GitHub rejects, a token that is not fine-grained or expires within a day,
// and a token whose account cannot write the repository; it only reads (two
// GETs, never a write), and the token never reaches argv or the output.
func TestPackageTokenPreflight(t *testing.T) {
	for _, tt := range preflightCases {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"FAKE_VALID": validToken, "FAKE_EXPIRY": tt.expiry, "FAKE_PUSH": tt.push}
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
			for _, secret := range []string{validToken, staleToken, "TOKEN0123"} {
				if strings.Contains(r.out, secret) || strings.Contains(r.calls, secret) {
					t.Errorf("the token reached the output or gh's argv:\n%s\n%s", r.out, r.calls)
				}
			}
			for _, write := range []string{"-X", "--method", "POST", "graphql", "-f ", "--input"} {
				if strings.Contains(r.calls, write) {
					t.Errorf("the preflight wrote (%q):\n%s", write, r.calls)
				}
			}
		})
	}
}
