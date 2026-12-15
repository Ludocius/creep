#!/usr/bin/env bash
# Refuses to release a final tag whose README does not announce it (#686,
# ADR 0045). The release-prep pull request (CONTRIBUTING.md, Releasing) must
# land on main before the final tag, so the tagged commit's README carries a
# line that starts with the release note marker:
#   > **[`vX.Y.Z`](https://github.com/Ludocius/creep/releases/tag/vX.Y.Z) is released**
# A prerelease (a tag with -) is not checked. The release workflow's ancestry
# job runs it before any approval of the release environment.
# Usage: readme-release.sh <tag> [readme]  (default README.md)
# Exit: 0 announced or prerelease, 1 not announced, 2 not a version tag.
set -euo pipefail

tag="${1:-}"
readme="${2:-README.md}"

# The tag comes from the push; it is printed only once it matches a version,
# so a hostile ref name never reaches the log as a workflow command.
semver='^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$'
if ! [[ "$tag" =~ $semver ]]; then
  echo "::error::readme-release.sh: the tag is not vX.Y.Z or vX.Y.Z-<prerelease>; refusing to release" >&2
  exit 2
fi

if [[ "$tag" == *-* ]]; then
  echo "$tag is a prerelease: the README release note is not checked"
  exit 0
fi

marker="> **[\`$tag\`](https://github.com/Ludocius/creep/releases/tag/$tag) is released**"
if [ -f "$readme" ] && awk -v m="$marker" 'index($0, m) == 1 { found = 1 } END { exit !found }' "$readme"; then
  echo "README.md announces $tag"
  exit 0
fi

{
  echo "::error::README.md does not announce $tag; refusing to release."
  echo "Merge the release-prep pull request first (CONTRIBUTING.md, Releasing): README.md's release note must start with"
  echo "  $marker"
  echo "and its milestone badge and roadmap link must name the next milestone; also update AGENTS.md Current state, the wiki Roadmap row and vX.Y-Progress page, and the claude.ai artifact."
} >&2
exit 1
