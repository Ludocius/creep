#!/usr/bin/env bash
# Every release archive in DIST must hold NOTICE, THIRD_PARTY_NOTICES and
# LICENSE at its root: the binary embeds the MIT-licensed gitleaks rules
# (#636) and links Go code under BSD, MIT and Apache-2.0 licenses (#639),
# whose notices must travel with each copy. Run by release.yml's dry-run on goreleaser's real
# output; internal/tools/releasescripts tests it.
# Usage: archive-files.sh DIST
set -euo pipefail

dist="${1:?usage: archive-files.sh DIST}"
required=(NOTICE THIRD_PARTY_NOTICES LICENSE)

shopt -s nullglob
archives=("$dist"/*.tar.gz "$dist"/*.zip)
if [ "${#archives[@]}" -eq 0 ]; then
  echo "::error::no release archive in $dist"
  exit 1
fi

# list prints one member name per line, exactly as the archive stores it.
list() {
  case "$1" in
    *.tar.gz) tar -tzf "$1" ;;
    *.zip) unzip -Z1 "$1" ;;
  esac
}

status=0
for archive in "${archives[@]}"; do
  if ! members="$(list "$archive")"; then
    echo "::error::cannot list $(basename "$archive")"
    status=1
    continue
  fi
  for want in "${required[@]}"; do
    if ! grep -qxF "$want" <<<"$members"; then
      echo "::error::$(basename "$archive") has no $want at its root"
      status=1
    fi
  done
done
[ "$status" -eq 0 ] && echo "every archive holds ${required[*]} at its root: ${#archives[@]} archives"
exit "$status"
