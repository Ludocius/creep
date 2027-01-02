#!/usr/bin/env bash
# Usage: release-verify.sh <tag> <empty dir>
#
# Checks a published release the way its users are told to (#775): downloads
# its assets into <dir> and runs the commands of the site's Install page and
# SECURITY.md, which the README points to, on them, for every archive, then
# starts the linux/amd64 binary. The release train runs it on the release
# candidate before it prints the commands for the final tag, in a job without
# any secret, because cosign and the binary run there. TestReleaseVerifyMatchesTheDocs
# (internal/tools/releasescripts) keeps the commands the documented ones.
set -euo pipefail

tag="${1:-}"
dir="${2:-}"
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]] || { echo "::error::release-verify: the tag must be vX.Y.Z or vX.Y.Z-rc.N" >&2; exit 2; }
[[ -n "$dir" && -d "$dir" && -z "$(ls -A "$dir")" ]] || { echo "::error::release-verify: the target must be an empty directory" >&2; exit 2; }
version="${tag#v}"
cd "$dir"

gh release download "$tag" --repo Ludocius/creep
# A missing archive must not pass as nothing to check.
for platform in darwin_amd64.tar.gz darwin_arm64.tar.gz linux_amd64.tar.gz linux_arm64.tar.gz windows_amd64.zip windows_arm64.zip; do
  [[ -s "creep_${version}_$platform" ]] || { echo "::error::release-verify: $tag has no creep_${version}_$platform" >&2; exit 1; }
done

cosign verify-blob \
  --certificate-identity "https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/$tag" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --bundle checksums.txt.sigstore.json checksums.txt
sha256sum --check --ignore-missing checksums.txt
for archive in "creep_${version}"_*.tar.gz "creep_${version}"_*.zip; do
  # --ignore-missing also skips a file checksums.txt does not list.
  grep -qE "^[0-9a-f]{64}  ${archive//./\\.}\$" checksums.txt || { echo "::error::release-verify: checksums.txt does not list $archive" >&2; exit 1; }
  gh attestation verify "$archive" \
    --repo Ludocius/creep \
    --signer-workflow Ludocius/creep/.github/workflows/release.yml \
    --source-ref "refs/tags/$tag"
done

tar -xzf "creep_${version}_linux_amd64.tar.gz" creep
got="$(./creep version)"
[[ "${got%%$'\n'*}" == "creep $tag" ]] || { echo "::error::release-verify: creep version does not print $tag" >&2; exit 1; }
echo "release-verify: $tag verifies as the install page says"
