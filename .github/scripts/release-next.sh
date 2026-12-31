#!/usr/bin/env bash
# Usage: release-next.sh prep|tag <version or tag> <commit>
#
# Prints, as Markdown for the run's summary, the commands with which the
# maintainer takes the release's next step (#795, ADR 0048): the release-prep
# pull request, or the tag. It creates nothing and needs no token. The plan
# job checked the commit, so the commands name it and not a branch.
set -euo pipefail

step="${1:-}"
tag="${2:-}"
commit="${3:-}"

fail() { echo "::error::release-next: $*" >&2; exit 1; }

# The final tags and -rc.1 of buildinfo's grammar; TestTagGrammarParity in
# internal/tools/releaseverify holds the two together.
grammar='^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})(-rc\.1)?$'
[[ "$tag" =~ $grammar ]] || fail "the tag must be vX.Y.Z or vX.Y.Z-rc.1"
[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || fail "the commit must be a full commit ID"

case "$step" in
tag)
  cat <<TEXT
## Next: create \`$tag\`

Every check passed for \`$commit\`. An admin creates the tag from a clone of this repository:

\`\`\`sh
git fetch origin main
git tag -s $tag -m $tag $commit
git push origin refs/tags/$tag
\`\`\`

Then approve the \`release\` environment on the Release run it starts, after checking that the run's commit is the one above. If anything was merged or reopened since this run, dispatch the release train again instead: these commands do not repeat its checks.
TEXT
  ;;
prep)
  [[ "$tag" != *-* ]] || fail "the version must be a final vX.Y.Z"
  [[ "${GITHUB_RUN_ID:-}" =~ ^[0-9]{1,20}$ ]] || fail "GITHUB_RUN_ID is not a number"
  # A folder of its own per run and cp, not mv: Move-Item, which PowerShell
  # calls mv, does not overwrite README.md.
  draft="../creep-release-readme-$GITHUB_RUN_ID"
  cat <<TEXT
## Next: open the release-prep pull request of \`$tag\`

Every check passed for \`$commit\`. An admin starts from the drafted README.md of this run (kept for a week):

\`\`\`sh
git fetch origin main
git switch -c release-prep/$tag $commit
gh run download $GITHUB_RUN_ID --name release-readme --dir $draft
cp $draft/README.md README.md
\`\`\`

Before you open it:

- README.md: rewrite the drafted release note. It lists this milestone's merged pull requests by release-note label; keep the line's start as it is.
- AGENTS.md, Current state only: \`$tag\` is the latest release.
- The wiki (Roadmap row, progress page), checked before you push it with \`go run ./internal/tools/doclint -wiki <clone>\`, and the claude.ai artifact.
- Change nothing else: the train refuses to go on when any other file, a GIF included, changed after the commit the release reviews recorded.

\`\`\`sh
git commit -s -a -m "chore(release): prepare $tag"
git push -u origin release-prep/$tag
gh pr create --base main --label type/chore --label skip-changelog --fill
\`\`\`

After an admin merges it and \`ci.yml\` is green on the merge commit, dispatch the release train again.
TEXT
  ;;
*) fail "the step must be prep or tag" ;;
esac
