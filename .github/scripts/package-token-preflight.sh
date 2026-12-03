#!/usr/bin/env bash
# Checks PACKAGE_REPOS_TOKEN before a release is tagged or published (#413):
# v0.7.0's package pull request failed after the release was public, first
# with 403 (no Pull requests write), then with 401 (a stale environment
# secret). The release workflow's package-token job runs it in the `release`
# environment and `release` needs that job; the maintainer runs it after a
# rotation with `make package-token`, the token on stdin.
#
# It fails on a token that is not fine-grained, one GitHub rejects (401), one
# that expires within a day, one whose account cannot write Ludocius/creep,
# or one without Pull requests write. GitHub has no read-only call that
# reports a fine-grained token's own permissions, so the last check asks to
# open a pull request from main into main (maintainer decision, #413): GitHub
# checks the permission first, so 403 or 404 means no Pull requests write and
# 422 "No commits between" means the token has it and nothing was opened. A
# 201 should never happen; the script then closes that pull request and fails.
#
# Usage: package-token-preflight.sh <tag>   (token in PACKAGE_REPOS_TOKEN)
#        package-token-preflight.sh --stdin (token on stdin, never on argv)
set +x
set -euo pipefail
shopt -s inherit_errexit

repo=Ludocius/creep
warn_days=14

fail() { echo "::error::$*" >&2; exit 1; }

# read_token reads one line from stdin without echoing it on a terminal.
read_token() {
  local prompt=""
  if [ -t 0 ]; then prompt="PACKAGE_REPOS_TOKEN: "; fi
  IFS= read -rs -p "$prompt" PACKAGE_REPOS_TOKEN || true
  if [ -t 0 ]; then echo >&2; fi
  PACKAGE_REPOS_TOKEN="${PACKAGE_REPOS_TOKEN%$'\r'}"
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
  at="$(date -u -d "$expiry" +%s 2>/dev/null)" || fail "cannot read the token expiry $expiry"
  left=$((at - $(date -u +%s)))
  test "$left" -gt 86400 || fail "PACKAGE_REPOS_TOKEN expires within a day ($expiry); rotate it"
  if [ "$left" -lt $((warn_days * 86400)) ]; then
    echo "::warning::PACKAGE_REPOS_TOKEN expires on $expiry; rotate it before the next release"
  fi
}

# check_repo reads the repository with the token: a 401 is a token GitHub
# rejects, and permissions.push says whether its account can write.
check_repo() {
  local headers errors push
  headers="$(mktemp)"
  errors="$(mktemp)"
  if ! gh api --include "repos/$repo" >"$headers" 2>"$errors"; then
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

# probe_pull_write asks for a pull request from main into main, which GitHub
# refuses with 422 "No commits between" only after the token passed its
# Pull requests write check. The body goes in a file, never on argv.
probe_pull_write() {
  local request reply errors
  request="$(mktemp)"
  reply="$(mktemp)"
  errors="$(mktemp)"
  printf '{"head":"main","base":"main","title":"creep token preflight (never opened)"}\n' >"$request"
  if gh api -X POST "repos/$repo/pulls" --input "$request" >"$reply" 2>"$errors"; then
    close_opened "$reply"
  fi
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
  if [ -z "${PACKAGE_REPOS_TOKEN:-}" ]; then
    echo "::warning::PACKAGE_REPOS_TOKEN is not set in the release environment; no pull request will move the cask and the manifest to $tag"
    exit 0
  fi
fi
test -n "${PACKAGE_REPOS_TOKEN:-}" || fail "no token on stdin"
[[ "$PACKAGE_REPOS_TOKEN" =~ ^github_pat_[A-Za-z0-9_]+$ ]] ||
  fail "PACKAGE_REPOS_TOKEN is not a fine-grained personal access token (github_pat_...); ADR 0040 asks for one scoped to $repo"

export GH_TOKEN="$PACKAGE_REPOS_TOKEN"
unset PACKAGE_REPOS_TOKEN
check_repo
probe_pull_write
echo "PACKAGE_REPOS_TOKEN authenticates, its account can write $repo and it has Pull requests write"
