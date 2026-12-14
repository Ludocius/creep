#!/usr/bin/env bash
# Checks that the digest pinning the tester's no-network container in
# .claude/agents/tester.md is a golang:<go.mod toolchain> image, and that it
# is still the multi-arch index digest that tag resolves to (#582, #598,
# ADR 0041). make check verifies the shape offline (internal/tools/budget),
# but only a registry read can tell that the digest belongs to the tag: a
# toolchain bump that moves the tag and keeps the old digest would make
# Docker run the old Go. Runs from the repository root in weekly.yml's
# tester-digest job.
#
# It fails (exit 1) on a Go version mismatch: a malformed, missing or
# duplicated pin, a pin naming another golang:<v> than go.mod's toolchain,
# or a pinned digest that is not a golang:<v> index in the registry; and on
# any registry answer it cannot trust. Two outcomes are not drift and end
# with exit 0, a warning and status=<outcome> in $GITHUB_OUTPUT, which the
# report job turns into a note on the weekly tracking issue (#598):
#   republished  the tag moved to a new digest for the same Go version (a
#                base-image refresh); the pin still runs that Go
#   unavailable  Docker Hub kept answering 429, 5xx or timing out after
#                bounded retries on the tag lookup, so nothing was checked
#                this week; once the tag is seen to move, a pin that cannot
#                be verified fails instead
set -euo pipefail

fail() {
  echo "tester-digest: $*" >&2
  exit 1
}

# outcome records the result for the report job; the values are fixed words.
outcome() {
  [ -z "${GITHUB_OUTPUT:-}" ] || echo "status=$1" >> "$GITHUB_OUTPUT"
}

# note ends the check without failing it. Every interpolated value was
# validated above (a version of digits and dots, sha256 hex digests), so it
# cannot inject a workflow command.
note() {
  outcome "$1"
  echo "::warning title=tester-digest::$2"
  exit 0
}

errfile="$(mktemp)"
trap 'rm -f "$errfile"' EXIT

# transient tells a registry that may answer later (rate limit, server
# error, a DNS or connect timeout, both "i/o timeout") from one that
# answered no: only the first is retried and noted; not found,
# unauthorized, an unknown host (no such host) or a missing docker fail
# closed.
transient() {
  [ "$1" = 124 ] && return 0
  grep -qiE 'toomanyrequests|too many requests|: 429 |: 5[0-9]{2} |internal server error|bad gateway|service unavailable|gateway time-?out|i/o timeout|tls handshake timeout|connection reset by peer' "$errfile"
}

# inspect sets answer to the registry's answer for image $1 in format $2,
# or returns 1 when the registry still fails transiently after three
# attempts, 15 s then 45 s apart, each bounded to 30 s (two lookups fit the
# job's timeout). Any other error fails.
inspect() {
  local attempt code
  for attempt in 1 2 3; do
    code=0
    answer="$(timeout 30 docker buildx imagetools inspect --format "$2" "$1" 2>"$errfile")" || code=$?
    [ "$code" = 0 ] && return 0
    cat "$errfile" >&2
    transient "$code" || fail "cannot resolve $1 in the registry"
    [ "$attempt" = 3 ] || sleep $((15 * 3 ** (attempt - 1)))
  done
  return 1
}

# one_line sets line to the only non-empty line of answer; one descriptor
# gives one line, and any other count is not an answer to trust.
one_line() {
  local lines
  lines="$(grep -c . <<< "$answer" || true)"
  [ "$lines" = 1 ] || fail "$1 resolved to $lines non-empty lines, want exactly 1"
  line="$(grep . <<< "$answer")"
}

is_index() {
  case "$1" in
    application/vnd.oci.image.index.v1+json | application/vnd.docker.distribution.manifest.list.v2+json) return 0 ;;
  esac
  return 1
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
# Only this first lookup may end as unavailable: nothing is known yet.
inspect "golang:$version" '{{.Manifest.MediaType}} {{.Manifest.Digest}}' ||
  note unavailable "Docker Hub did not answer for golang:$version after 3 attempts (rate limit, 5xx or timeout); the tester digest was not checked"
one_line "golang:$version"
read -r media resolved rest <<< "$line" || true
is_index "$media" || fail "golang:$version resolved to media type '$media', want a multi-arch index"
[ -z "$rest" ] && [[ "$resolved" =~ ^sha256:[0-9a-f]{64}$ ]] || fail "golang:$version resolved to no sha256 index digest"
if [ "$resolved" = "$pinned" ]; then
  outcome ok
  echo "tester-digest: golang:$version@$pinned is the tag's index digest"
  exit 0
fi

# The tag moved. Looking the pin up in library/golang by digest tells a
# republish of the same Go (each Linux image's version annotation is
# <version> or <version>-<variant>) from a pin left at another Go, which is
# the drift this check exists for. Entries without the annotation
# (attestations, Windows) are skipped; at least one must carry it. A moved
# tag never ends as a note unless the pin is verified, so a registry that
# stops answering here fails (#598, tester T1).
inspect "golang@$pinned" '{{.Manifest.MediaType}}{{range .Manifest.Manifests}} {{index .Annotations "org.opencontainers.image.version"}}{{end}}' ||
  fail "golang:$version moved to $resolved, and Docker Hub did not answer for the pinned $pinned after 3 attempts, so the pin could not be verified; update it (ADR 0041)"
one_line "golang@$pinned"
read -r media named <<< "$line" || true
is_index "$media" || fail "$tester pins $pinned, which is not a multi-arch index in the registry"
read -ra tags <<< "${named:-}"
[ "${#tags[@]}" -gt 0 ] || fail "$tester pins $pinned, which names no Go version; update the pin (ADR 0041)"
for tag in "${tags[@]}"; do
  [ "$tag" = "$version" ] && continue
  [[ "$tag" == "$version"-* && "${tag#"$version"-}" =~ ^[a-z0-9.]+(-[a-z0-9.]+)*$ ]] && continue
  fail "$tester pins $pinned, which is not a golang:$version image; update the pin to the tag's index digest $resolved (ADR 0041)"
done
note republished "golang:$version was republished: its index digest is $resolved, $tester pins $pinned (still Go $version); update the pin (ADR 0041)"
