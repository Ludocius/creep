#!/usr/bin/env bash
# Usage: release-checksums.sh <tag> <dir>
#
# Downloads checksums.txt of the published release <tag> into <dir> for the
# package-repos job, and fails closed unless it is the file package-verify
# checked (v0.11 release pentest P1): the release must report immutable, so
# its assets can no longer change after publication, and the downloaded
# file's sha256 must equal the digest GitHub reports for that asset. cosign
# stays off the runner that reads the App key; the immutable release and its
# digest tie this file to the one package-verify verified with cosign.
#
# It reads the release with gh and GH_TOKEN (contents: read) from
# GITHUB_REPOSITORY. A failed read or download, a mutable release, a missing or
# malformed digest, or a digest mismatch exits 1 and leaves no checksums.txt
# in <dir>; bad arguments exit 2 before any read.
set -euo pipefail

tag="${1:-}"
dir="${2:-}"

[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "::error::release-checksums: the tag must be a final vX.Y.Z" >&2; exit 2; }
[[ -n "$dir" && -d "$dir" ]] || { echo "::error::release-checksums: the target must be an existing directory" >&2; exit 2; }
[[ "${GITHUB_REPOSITORY:-}" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || { echo "::error::release-checksums: GITHUB_REPOSITORY is not owner/name" >&2; exit 2; }

file="$dir/checksums.txt"
rm -f "$file"

# "<immutable> <digest>": digest is "none" unless exactly one asset is named
# checksums.txt.
query='"\(.immutable) \([.assets[] | select(.name == "checksums.txt")] | if length == 1 then (.[0].digest // "none") else "none" end)"'
state="$(gh api "repos/$GITHUB_REPOSITORY/releases/tags/$tag" --jq "$query")" || {
  echo "::error::release-checksums: could not read release $tag" >&2
  exit 1
}
immutable="${state%% *}"
digest="${state#* }"
if [[ "$immutable" != true ]]; then
  echo "::error::release-checksums: release $tag is not immutable; its checksums.txt could have changed after package-verify" >&2
  exit 1
fi
if [[ ! "$digest" =~ ^sha256:[0-9a-f]{64}$ ]]; then
  echo "::error::release-checksums: release $tag reports no sha256 digest for exactly one checksums.txt" >&2
  exit 1
fi

if ! gh release download "$tag" --repo "$GITHUB_REPOSITORY" --dir "$dir" --pattern checksums.txt; then
  rm -f "$file" # a failed download may leave part of the file
  echo "::error::release-checksums: could not download checksums.txt of release $tag" >&2
  exit 1
fi
got="sha256:$(sha256sum "$file" | cut -d' ' -f1)"
if [[ "$got" != "$digest" ]]; then
  rm -f "$file"
  echo "::error::release-checksums: checksums.txt does not match the digest release $tag reports" >&2
  exit 1
fi
echo "release-checksums: checksums.txt matches the immutable release's $digest"
