#!/usr/bin/env bash
# Usage: release-prep-pr.sh <version> <commit> <README.md>
#
# Opens the release-prep pull request of <version> (#775, ADR 0045, ADR
# 0048): the branch release-prep/<version> off <commit>, the head of main the
# plan job checked, with the drafted README.md as its one change. The release
# train's prepare job runs it in the release-tag environment with a one-hour
# installation token of the release App in GH_TOKEN. It never writes main and
# never merges: the maintainer edits the note, adds AGENTS.md Current state
# and merges, and that merge carries the release on.
#
# As in package-repos.sh, the commit comes from createCommitOnBranch, so
# GitHub signs it, and is signed off by the App's bot account; a pull request
# opened with GITHUB_TOKEN would start no check. A branch an earlier run
# left stops it: delete the branch and dispatch the release again.
set +x
set -euo pipefail
shopt -s inherit_errexit

version="${1:-}"
commit="${2:-}"
readme="${3:-}"
repo=Ludocius/creep
branch="release-prep/$version"
title="chore(release): prepare $version"

fail() { echo "::error::release-prep-pr: $*" >&2; exit 1; }

[[ "$version" =~ ^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$ ]] || fail "the version must be a final vX.Y.Z"
[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || fail "the commit must be a full commit ID"
[[ -f "$readme" && -s "$readme" ]] || fail "there is no drafted README.md"
[[ "${RELEASE_APP_SLUG:-}" =~ ^[a-z0-9][a-z0-9-]{0,62}$ ]] || fail "RELEASE_APP_SLUG is not a GitHub App slug"
[[ -n "${GH_TOKEN:-}" ]] || fail "GH_TOKEN is empty: no App token was minted; check RELEASE_APP_ID and RELEASE_APP_PRIVATE_KEY in the release-tag environment"

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
reason() { head -c 300 "$work/errors" | tr -cd '[:print:] '; }

bot="$(gh api "users/$RELEASE_APP_SLUG%5Bbot%5D" --jq .id)" || fail "cannot read the App's bot account"
[[ "$bot" =~ ^[0-9]{1,20}$ ]] || fail "the App's bot account has no numeric id"
signoff="Signed-off-by: $RELEASE_APP_SLUG[bot] <$bot+$RELEASE_APP_SLUG[bot]@users.noreply.github.com>"

if ! gh api -X POST "repos/$repo/git/refs" -f "ref=refs/heads/$branch" -f "sha=$commit" --silent 2>"$work/errors"; then
  fail "cannot create $branch: $(reason); if an earlier run left it, delete it and dispatch the release again"
fi

# Every value is fixed or validated above and the file is base64, so the
# JSON needs no escaping. expectedHeadOid refuses a branch someone moved.
{
  printf '{"query":"mutation($input: CreateCommitOnBranchInput!) { createCommitOnBranch(input: $input) { commit { oid } } }",'
  printf '"variables":{"input":{"branch":{"repositoryNameWithOwner":"%s","branchName":"%s"},' "$repo" "$branch"
  printf '"expectedHeadOid":"%s","message":{"headline":"%s","body":"%s"},' "$commit" "$title" "$signoff"
  printf '"fileChanges":{"additions":[{"path":"README.md","contents":"%s"}]}}}}\n' "$(base64 -w0 "$readme")"
} >"$work/request"
gh api graphql --input "$work/request" --jq .data.createCommitOnBranch.commit.oid

cat >"$work/body" <<BODY
Release prep of \`$version\` (CONTRIBUTING.md, Releasing; ADR 0045), opened by the release train after its preconditions held on \`$commit\`.

**Merging this pull request goes on with the release**: once \`ci.yml\` is green on the merge commit, the train tags \`$version-rc.1\` there; after the maintainer approves its Release run and the published candidate verifies, it tags \`$version\` on the same commit. Before you merge:

- [ ] README.md: rewrite the drafted release note. It lists this milestone's merged pull requests by release-note label; keep the line's start as it is.
- [ ] AGENTS.md, Current state only: \`$version\` is the latest release.
- [ ] The wiki (Roadmap row, progress page) and the claude.ai artifact, which Actions cannot write.
- [ ] Nothing else changed: the train refuses to tag when any other file, a GIF included, changed after the commit the release reviews recorded.
- [ ] The agent loop's review of this pull request (AGENTS.md).

To stop the release, close this pull request without merging it.
BODY
number="$(gh api -X POST "repos/$repo/pulls" -f "head=$branch" -f base=main -f "title=$title" -F "body=@$work/body" --jq .number)" ||
  fail "cannot open the pull request from $branch; delete the branch and dispatch the release again"
[[ "$number" =~ ^[0-9]{1,10}$ ]] || fail "the pull request number is not a number"
echo "opened https://github.com/$repo/pull/$number"
gh api -X POST "repos/$repo/issues/$number/labels" -f "labels[]=type/chore" -f "labels[]=skip-changelog" --silent ||
  fail "cannot label pull request #$number; add type/chore and skip-changelog by hand"
