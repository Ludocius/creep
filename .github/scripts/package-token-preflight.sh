#!/usr/bin/env bash
# Checks PACKAGE_REPOS_TOKEN before a release is tagged or published (#413):
# v0.7.0's package pull request failed after the release was public, first
# with 403 (no Pull requests write), then with 401 (a stale environment
# secret). The release workflow's package-token job runs it in the `release`
# environment and `release` needs that job; the maintainer runs it after a
# rotation with `make package-token`, the token on stdin.
#
# It fails on a missing token, one that is not fine-grained, one GitHub
# rejects (401), one that expires within a day, one whose account cannot
# write Ludocius/creep, one without Contents write or one without Pull
# requests write. GitHub has no read-only call that reports a fine-grained
# token's own permissions, and permissions.push reports the account's role,
# not the token's (v0.8 pentest PT8-1). So the last two checks ask for writes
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
warn_days=14
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

fail() { echo "::error::$*" >&2; exit 1; }

# read_token reads one line from stdin without echoing it on a terminal.
read_token() {
  local prompt=""
  if [ -t 0 ]; then prompt="PACKAGE_REPOS_TOKEN: "; fi
  IFS= read -rs -p "$prompt" PACKAGE_REPOS_TOKEN || true
  if [ -t 0 ]; then echo >&2; fi
  PACKAGE_REPOS_TOKEN="${PACKAGE_REPOS_TOKEN%$'\r'}"
}

# fail_if_rate_limited fails with a retry message when GitHub refused the
# call for its rate limit (x-ratelimit-remaining: 0, or a primary or
# secondary rate limit message), so no one rotates a good token.
fail_if_rate_limited() { # file...
  if grep -qiE '^x-ratelimit-remaining: *0([^0-9]|$)|rate limit' "$@"; then
    fail "GitHub rate-limited the token check; wait and re-run it (the token was not judged)"
  fi
}

# epoch_of prints the Unix time of "YYYY-MM-DD HH:MM:SS" with an optional
# "UTC" or +HHMM/-HHMM zone, in shell arithmetic, so it works with GNU and
# BSD date alike (days_from_civil, H. Hinnant).
epoch_of() { # expiry
  local re='^([0-9]{4})-([0-9]{2})-([0-9]{2}) ([0-9]{2}):([0-9]{2}):([0-9]{2})( (UTC|([+-])([0-9]{2})([0-9]{2})))?$'
  [[ "$1" =~ $re ]] || return 1
  local y=$((10#${BASH_REMATCH[1]})) m=$((10#${BASH_REMATCH[2]})) d=$((10#${BASH_REMATCH[3]})) era doy days zone=0
  if [ -n "${BASH_REMATCH[9]}" ]; then
    zone=$(((10#${BASH_REMATCH[10]} * 60 + 10#${BASH_REMATCH[11]}) * 60))
    if [ "${BASH_REMATCH[9]}" = - ]; then zone=$((-zone)); fi
  fi
  if [ "$m" -le 2 ]; then y=$((y - 1)); fi
  era=$((y / 400))
  doy=$(((153 * (m > 2 ? m - 3 : m + 9) + 2) / 5 + d - 1))
  days=$((era * 146097 + (y - era * 400) * 365 + (y - era * 400) / 4 - (y - era * 400) / 100 + doy - 719468))
  echo $((days * 86400 + 10#${BASH_REMATCH[4]} * 3600 + 10#${BASH_REMATCH[5]} * 60 + 10#${BASH_REMATCH[6]} - zone))
}

# check_expiry fails on a token that expires within a day and warns within
# warn_days; GitHub sends the expiry in a header of every response.
check_expiry() { # headers-file
  local expiry at left
  expiry="$(tr -d '\r' <"$1" | sed -n 's/^[Gg]it[Hh]ub-[Aa]uthentication-[Tt]oken-[Ee]xpiration: *//p' | head -n1)"
  expiry="${expiry//[^0-9A-Za-z :+-]/}"
  if [ -z "$expiry" ]; then
    echo "::warning::PACKAGE_REPOS_TOKEN has no expiry; ADR 0040 asks for 90 days at most"
    return
  fi
  at="$(epoch_of "$expiry")" || fail "cannot read the token expiry $expiry"
  left=$((at - $(date -u +%s)))
  test "$left" -gt 86400 || fail "PACKAGE_REPOS_TOKEN expires within a day ($expiry); rotate it"
  if [ "$left" -lt $((warn_days * 86400)) ]; then
    echo "::warning::PACKAGE_REPOS_TOKEN expires on $expiry; rotate it before the next release"
  fi
}

# check_repo reads the repository with the token: a 401 is a token GitHub
# rejects, and permissions.push says whether its account can write.
check_repo() {
  local headers="$work/headers" errors="$work/errors" push
  if ! gh api --include "repos/$repo" >"$headers" 2>"$errors"; then
    fail_if_rate_limited "$headers" "$errors"
    grep -q '(HTTP 401)' "$errors" &&
      fail "GitHub rejects PACKAGE_REPOS_TOKEN (HTTP 401): it expired, was revoked, or the release environment holds a stale value; rotate it"
    fail "cannot read $repo with PACKAGE_REPOS_TOKEN: $(head -c 200 "$errors" | tr -cd '[:print:] ')"
  fi
  check_expiry "$headers"
  push="$(gh api "repos/$repo" --jq .permissions.push 2>"$errors")" ||
    fail "cannot read the permissions of $repo: $(head -c 200 "$errors" | tr -cd '[:print:] ')"
  test "$push" = true ||
    fail "PACKAGE_REPOS_TOKEN cannot write $repo; it needs Contents and Pull requests read and write on $repo (ADR 0040)"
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
    fail "PACKAGE_REPOS_TOKEN lacks Contents write on $repo; give it Contents read and write (ADR 0040) and rotate it"
  grep -q '(HTTP 422)' "$errors" && grep -q 'Object does not exist' "$reply" && return 0
  fail "cannot tell whether PACKAGE_REPOS_TOKEN has Contents write: $(head -c 200 "$errors" | tr -cd '[:print:] ')"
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
    fail "PACKAGE_REPOS_TOKEN lacks Pull requests write on $repo; give it Pull requests read and write (ADR 0040) and rotate it"
  grep -q '(HTTP 422)' "$errors" && grep -q 'No commits between' "$reply" && return 0
  fail "cannot tell whether PACKAGE_REPOS_TOKEN has Pull requests write: $(head -c 200 "$errors" | tr -cd '[:print:] ')"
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
    fail "PACKAGE_REPOS_TOKEN is not set in the release environment; no pull request would move the cask and the manifest to $tag. Store the token (wiki Release page) and re-run"
fi
test -n "${PACKAGE_REPOS_TOKEN:-}" || fail "no token on stdin"
[[ "$PACKAGE_REPOS_TOKEN" =~ ^github_pat_[A-Za-z0-9_]+$ ]] ||
  fail "PACKAGE_REPOS_TOKEN is not a fine-grained personal access token (github_pat_...); ADR 0040 asks for one scoped to $repo"

export GH_TOKEN="$PACKAGE_REPOS_TOKEN"
unset PACKAGE_REPOS_TOKEN
check_repo
probe_contents_write
probe_pull_write
echo "PACKAGE_REPOS_TOKEN authenticates, its account can write $repo and it has Contents and Pull requests write"
