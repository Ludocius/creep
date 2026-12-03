#!/usr/bin/env bash
# Checks PACKAGE_REPOS_TOKEN before a release is tagged or published (#413):
# v0.7.0's package pull request failed after the release was public, first
# with 403 (no Pull requests write), then with 401 (a stale environment
# secret). The release workflow's package-token job runs it in the `release`
# environment and `release` needs that job; the maintainer runs it after a
# rotation with `make package-token`, the token on stdin.
#
# It makes read-only GET calls only and never writes. It fails on a token
# that is not fine-grained, one GitHub rejects (401), one that expires within
# a day, or one whose account cannot write Ludocius/creep. GitHub has no
# read-only call that reports a fine-grained token's own permissions, so
# Pull requests write cannot be proven here; the rotation steps on the wiki
# Release page list it, and package-repos.sh still fails on a 403.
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
echo "PACKAGE_REPOS_TOKEN authenticates and its account can write $repo; Pull requests write cannot be read back, so check it on the token's settings page"
