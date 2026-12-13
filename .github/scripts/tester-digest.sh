#!/usr/bin/env bash
# Checks that the digest pinning the tester's no-network container in
# .claude/agents/tester.md is the multi-arch index digest that
# golang:<go.mod toolchain> resolves to in the registry (#582, ADR 0041).
# make check verifies the shape offline (internal/tools/budget), but only a
# registry read can tell that the digest belongs to the tag: a toolchain bump
# that moves the tag and keeps the old digest would make Docker run the old
# Go. Runs from the repository root in weekly.yml's tester-digest job; every
# failure, an unreachable registry or an answer with no index digest
# included, exits 1.
set -euo pipefail

fail() {
  echo "tester-digest: $*" >&2
  exit 1
}

tester=.claude/agents/tester.md

mapfile -t versions < <(tr -d '\r' < go.mod | sed -nE 's/^toolchain[[:space:]]+go([0-9]+\.[0-9]+(\.[0-9]+)?)[[:space:]]*$/\1/p')
[ "${#versions[@]}" -eq 1 ] || fail "go.mod must have exactly one toolchain go<x.y[.z]> line, found ${#versions[@]}"
version="${versions[0]}"

# Every whole word (up to a space, backtick or quote) that names golang and
# carries an @ is a pin, so a registry prefix, a trailing character or a
# second pin in any case is seen and fails the exact match below.
mapfile -t pins < <(tr -d '\r' < "$tester" | { grep -oE "[^[:space:]\`\"']*golang:[^[:space:]\`\"']*@[^[:space:]\`\"']*" || true; } | sort -u)
[ "${#pins[@]}" -eq 1 ] || fail "$tester must pin exactly one golang image by digest, found ${#pins[@]}"
pin="${pins[0]}"
[[ "$pin" =~ ^golang:([0-9]+\.[0-9]+(\.[0-9]+)?)@(sha256:[0-9a-f]{64})$ ]] ||
  fail "$tester pin $pin is not golang:<version>@sha256:<64 lowercase hex>"
[ "${BASH_REMATCH[1]}" = "$version" ] || fail "$tester pins golang:${BASH_REMATCH[1]}, go.mod's toolchain is $version"
pinned="${BASH_REMATCH[3]}"

# The top-level descriptor of a multi-arch tag is its index; a platform
# manifest would pin one architecture, so it fails too.
answer="$(docker buildx imagetools inspect --format '{{.Manifest.MediaType}} {{.Manifest.Digest}}' "golang:$version")" ||
  fail "cannot resolve golang:$version in the registry"
# One descriptor gives one line; any other count is not an answer to trust.
lines="$(grep -c . <<< "$answer" || true)"
[ "$lines" = 1 ] || fail "golang:$version resolved to $lines non-empty lines, want exactly 1"
read -r media resolved rest < <(grep . <<< "$answer") || true
case "$media" in
  application/vnd.oci.image.index.v1+json | application/vnd.docker.distribution.manifest.list.v2+json) ;;
  *) fail "golang:$version resolved to media type '$media', want a multi-arch index" ;;
esac
[ -z "$rest" ] && [[ "$resolved" =~ ^sha256:[0-9a-f]{64}$ ]] || fail "golang:$version resolved to no sha256 index digest"
[ "$resolved" = "$pinned" ] || fail "$tester pins golang:$version@$pinned, but the tag's index digest is $resolved; update the pin (ADR 0041)"
echo "tester-digest: golang:$version@$pinned is the tag's index digest"
