#!/usr/bin/env bash
# Checks the package token before a release is built or published (#413):
# v0.7.0's package pull request failed after the release was public, first
# with 403 (no Pull requests write), then with 401 (a stale environment
# secret), and v0.8.0 stopped here on an expired PAT (#429). The token is now
# a one-hour installation token of the maintainer's GitHub App, minted by the
# release workflow's package-token job in the `release` environment and
# passed in PACKAGE_REPOS_TOKEN; `release` needs that job. The maintainer can
# check a hand-minted installation token with `make package-token`, the
# token on stdin.
#
# It fails on a missing token, one that is not an installation token, one
# GitHub rejects (401), one without Contents write or one without Pull
# requests write. GitHub has no read-only call that reports a token's own
# permissions (v0.8 pentest PT8-1). So the last two checks ask for writes
# GitHub refuses after its permission check (maintainer decision, #413):
# a branch at the all-zero object, where 422 "Object does not exist" means
# Contents write, and a pull request from main into main, where 422 "No
# commits between" means Pull requests write; 403 or 404 means the token
# lacks the permission. A 201 should never happen; the script then deletes
# that branch or closes that pull request and fails. A rate limit is
# reported as one, not as a bad token.
#
# Usage: package-token-preflight.sh <tag>   (token in PACKAGE_REPOS_TOKEN)
#        package-token-preflight.sh --stdin (token on stdin, never on argv)
set +x
set -euo pipefail
shopt -s inherit_errexit

repo=Ludocius/creep
probe_ref=heads/creep-token-preflight-never-created
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

fail() { echo "::error::$*" >&2; exit 1; }

# read_token reads one line from stdin without echoing it on a terminal.
read_token() {
  local prompt=""
  if [ -t 0 ]; then prompt="installation token: "; fi
  IFS= read -rs -p "$prompt" PACKAGE_REPOS_TOKEN || true
  if [ -t 0 ]; then echo >&2; fi
  PACKAGE_REPOS_TOKEN="${PACKAGE_REPOS_TOKEN%$'\r'}"
}

# fail_if_rate_limited fails with a retry message when GitHub refused the
# call for its rate limit (x-ratelimit-remaining: 0, or a primary or
# secondary rate limit message), so no one replaces a good App key.
fail_if_rate_limited() { # file...
  if grep -qiE '^x-ratelimit-remaining: *0([^0-9]|$)|rate limit' "$@"; then
    fail "GitHub rate-limited the token check; wait and re-run it (the token was not judged)"
  fi
}

# check_repo reads the repository with the token: a 401 is a token GitHub
# rejects.
check_repo() {
  local headers="$work/headers" errors="$work/errors"
  if ! gh api --include "repos/$repo" >"$headers" 2>"$errors"; then
    fail_if_rate_limited "$headers" "$errors"
    grep -q '(HTTP 401)' "$errors" &&
      fail "GitHub rejects the package token (HTTP 401): it expired or was revoked; re-run the job, and if it fails again check the App's installation and key (ADR 0040)"
    fail "cannot read $repo with the package token: $(head -c 200 "$errors" | tr -cd '[:print:] ')"
  fi
}

# probe_contents_write asks to create a branch at the all-zero object, which
# GitHub refuses with 422 "Object does not exist" only after the token passed
# its Contents write check. The body goes in a file, never on argv.
probe_contents_write() {
  local request="$work/request" reply="$work/reply" errors="$work/errors"
  printf '{"ref":"refs/%s","sha":"%040d"}\n' "$probe_ref" 0 >"$request"
  if gh api --include -X POST "repos/$repo/git/refs" --input "$request" >"$reply" 2>"$errors"; then
    delete_created
  fi
  fail_if_rate_limited "$reply" "$errors"
  grep -qE '\(HTTP (403|404)\)' "$errors" &&
    fail "the package token lacks Contents write on $repo; give the App and its token step Contents read and write (ADR 0040)"
  grep -q '(HTTP 422)' "$errors" && grep -q 'Object does not exist' "$reply" && return 0
  fail "cannot tell whether the package token has Contents write: $(head -c 200 "$errors" | tr -cd '[:print:] ')"
}

# delete_created deletes the branch the probe should never have created,
# then fails: GitHub no longer refuses it, so the probe cannot be trusted.
delete_created() {
  gh api -X DELETE "repos/$repo/git/refs/$probe_ref" --silent ||
    fail "the probe created $probe_ref on $repo and deleting it failed; delete it by hand"
  fail "the probe created $probe_ref at the all-zero object on $repo (now deleted); GitHub no longer refuses it, so the preflight cannot be trusted"
}

# probe_pull_write asks for a pull request from main into main, which GitHub
# refuses with 422 "No commits between" only after the token passed its
# Pull requests write check. The body goes in a file, never on argv.
probe_pull_write() {
  local request="$work/request" reply="$work/reply" errors="$work/errors"
  printf '{"head":"main","base":"main","title":"creep token preflight (never opened)"}\n' >"$request"
  if gh api --include -X POST "repos/$repo/pulls" --input "$request" >"$reply" 2>"$errors"; then
    close_opened "$reply"
  fi
  fail_if_rate_limited "$reply" "$errors"
  grep -qE '\(HTTP (403|404)\)' "$errors" &&
    fail "the package token lacks Pull requests write on $repo; give the App and its token step Pull requests read and write (ADR 0040)"
  grep -q '(HTTP 422)' "$errors" && grep -q 'No commits between' "$reply" && return 0
  fail "cannot tell whether the package token has Pull requests write: $(head -c 200 "$errors" | tr -cd '[:print:] ')"
}

# close_opened closes the pull request the probe should never have opened,
# then fails: GitHub no longer refuses it, so the probe cannot be trusted.
close_opened() { # reply-file
  local number
  number="$(grep -oE '"number": *[0-9]+' "$1" | head -n1 | grep -oE '[0-9]+$' || true)"
  test -n "$number" || fail "the probe opened a pull request on $repo whose number is unknown; close it by hand"
  gh api -X PATCH "repos/$repo/pulls/$number" -f state=closed --silent ||
    fail "the probe opened pull request #$number on $repo and closing it failed; close it by hand"
  fail "the probe opened pull request #$number from main into main on $repo (now closed); GitHub no longer refuses it, so the preflight cannot be trusted"
}

if [ "${1:-}" = --stdin ]; then
  read_token
else
  tag="${1:?usage: package-token-preflight.sh <tag> | --stdin}"
  if [[ "$tag" == *-* ]]; then
    echo "::notice::$tag is a prerelease; package-repos opens no pull request, so the token is not checked"
    exit 0
  fi
  test -n "${PACKAGE_REPOS_TOKEN:-}" ||
    fail "PACKAGE_REPOS_TOKEN is empty: the App token step minted none, so no pull request would move the cask and the manifest to $tag. Check PACKAGE_APP_ID and PACKAGE_APP_PRIVATE_KEY in the release environment (wiki Release page) and re-run"
fi
test -n "${PACKAGE_REPOS_TOKEN:-}" || fail "no token on stdin"
# GitHub may change the installation token's length and characters; only the
# ghs_ prefix is stable, and it alone tells an App token from a PAT.
[[ "$PACKAGE_REPOS_TOKEN" =~ ^ghs_[!-~]+$ ]] ||
  fail "PACKAGE_REPOS_TOKEN is not a GitHub App installation token (ghs_...); ADR 0040 asks for one minted per run, scoped to $repo"

export GH_TOKEN="$PACKAGE_REPOS_TOKEN"
unset PACKAGE_REPOS_TOKEN
check_repo
probe_contents_write
probe_pull_write
echo "the package token authenticates and has Contents and Pull requests write on $repo"
