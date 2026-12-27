#!/usr/bin/env bash
# Usage: release-tag.sh <tag> <commit>
#
# Creates the release tag <tag>, vX.Y.Z or vX.Y.Z-rc.1, on <commit> (#775,
# ADR 0048). The release train's two tag jobs run it, each on a fresh runner
# in the release-tag environment, with a one-hour installation token of the
# release App in GH_TOKEN (Contents write on this repository only): the
# push that GITHUB_TOKEN makes would not start release.yml.
#
# The commit is the one the plan job checked, so main moving on meanwhile
# changes nothing. Creating a ref is atomic and never moves one: a tag that
# exists, whoever made it, fails here, and the release-tags ruleset keeps
# any tag from being moved or deleted. The tag is annotated, names the run
# that made it, and carries no signature of ours: users verify the cosign signature and the
# provenance of the release, not the tag (ADR 0026, SECURITY.md).
set +x
set -euo pipefail

tag="${1:-}"
commit="${2:-}"

fail() { echo "::error::release-tag: $*; no tag was created" >&2; exit 1; }

# The final tags and -rc.1 of buildinfo's grammar; TestTagGrammarParity in
# internal/tools/releaseverify holds the two together.
grammar='^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(-rc\.1)?$'
[[ "$tag" =~ $grammar ]] || fail "the tag must be vX.Y.Z or vX.Y.Z-rc.1"
[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || fail "the commit must be a full commit ID"
[[ "${GITHUB_REPOSITORY:-}" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || fail "GITHUB_REPOSITORY is not owner/name"
[[ "${GITHUB_RUN_ID:-}" =~ ^[0-9]{1,20}$ ]] || fail "GITHUB_RUN_ID is not a number"
[[ -n "${GH_TOKEN:-}" ]] || fail "GH_TOKEN is empty: no App token was minted; check RELEASE_APP_ID and RELEASE_APP_PRIVATE_KEY in the release-tag environment"

errors="$(mktemp)"
trap 'rm -f "$errors"' EXIT
reason() { head -c 300 "$errors" | tr -cd '[:print:] '; }

message="$tag

Created by https://github.com/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID"
object="$(gh api -X POST "repos/$GITHUB_REPOSITORY/git/tags" \
  -f "tag=$tag" -f "message=$message" -f "object=$commit" -f type=commit --jq .sha 2>"$errors")" ||
  fail "GitHub refused the tag object: $(reason)"
[[ "$object" =~ ^[0-9a-f]{40}$ ]] || fail "GitHub returned no tag object"

if ! gh api -X POST "repos/$GITHUB_REPOSITORY/git/refs" -f "ref=refs/tags/$tag" -f "sha=$object" --silent 2>"$errors"; then
  if grep -q 'Reference already exists' "$errors"; then
    fail "$tag already exists"
  fi
  fail "GitHub refused $tag: $(reason) (the App needs Contents write and its bypass in the release-tag-creation ruleset; ADR 0048)"
fi
echo "release-tag: created $tag on $commit"
