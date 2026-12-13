#!/usr/bin/env bash
# Runs go test over one shard of the module (#512), so CI can split the test
# run of each OS across two required jobs and make check can run the serial
# internal/cli tests as several processes at once.
#
# usage: test-shard.sh all|1|2 [go test flags...]
#
# internal/cli's scan tests change the working directory and the
# environment (scanRepo, isolateUserConfig: a scan reads both), so they
# cannot call t.Parallel; separate processes each have their own. Its
# top-level tests are split into parts by name: part i runs the tests
# CLI_PARTS[i] matches and no earlier part does, the last part runs every
# test no earlier part matches. Every other package runs in shard 1 when
# SHARD1 lists it and in shard 2 otherwise; a package SOLO lists runs in
# a go test process of its own, started at once rather than queued behind
# the others (internal/sandbox mostly waits on Docker). Each set is built
# as the complement of the others, so shards 1 and 2 together run every
# package of go list ./... and every internal/cli test, once (ciscripts
# TestTestShardCoversEverything). "all" runs everything, as make check
# does locally.
#
# It keeps to bash 3.2, macOS's bash: no mapfile, no nameref, and no
# expansion of an array that may be empty, which bash before 4.4 calls
# unbound under set -u.
set -euo pipefail

shard="${1-}"
[ "$#" -gt 0 ] && shift

# Packages that are CPU-heavy under -race; shard 1 also runs the static
# checks, so it gets them and only the first internal/cli part.
SHARD1=(internal/redact internal/reader internal/gateway internal/calibrate)
# Packages run in a process of their own, in whichever shard holds them.
SOLO=(internal/sandbox)
# Name patterns of the internal/cli parts; the last part takes the rest.
CLI_PARTS=('^Test[A-D]' '^Test[E-P]' '^Test(R|Scan[A-E])')
# The internal/cli parts each shard runs, numbered from 1.
case "$shard" in
  all) parts=(1 2 3 4) ;;
  1) parts=(1) ;;
  2) parts=(2 3 4) ;;
  *)
    echo "usage: test-shard.sh all|1|2 [go test flags...]; unknown shard \"$shard\"" >&2
    exit 2
    ;;
esac

# Assignments, not process substitution, so a failed go list fails the run.
module="$(go list -m)"
list="$(go list ./...)"
all=()
while IFS= read -r line; do
  [ -n "$line" ] && all+=("$line")
done <<<"$list"
cli="$module/internal/cli"

# listed reports whether package $1 is one of the module paths $2...
listed() {
  local want="$1" p
  shift
  for p in "$@"; do
    [ "$want" = "$module/$p" ] && return 0
  done
  return 1
}

# A listed package go list no longer reports would leave shard 1 unbalanced
# and the list stale: refuse it.
for p in "${SHARD1[@]}" "${SOLO[@]}" internal/cli; do
  found=0
  for ((k = 0; k < ${#all[@]}; k++)); do
    [ "${all[k]}" = "$module/$p" ] && found=1
  done
  if [ "$found" = 0 ]; then
    echo "test-shard.sh: $module/$p is not a package of go list ./..." >&2
    exit 2
  fi
done

pkgs=()
solo=()
for p in "${all[@]}"; do
  [ "$p" = "$cli" ] && continue
  case "$shard" in
    1) listed "$p" "${SHARD1[@]}" || continue ;;
    2) listed "$p" "${SHARD1[@]}" && continue ;;
  esac
  if listed "$p" "${SOLO[@]}"; then
    solo+=("$p")
  else
    pkgs+=("$p")
  fi
done

# cli_flags sets flags to the -run/-skip flags of internal/cli part $1.
cli_flags() {
  local i="$1" earlier="" k
  flags=()
  for ((k = 0; k < i - 1 && k < ${#CLI_PARTS[@]}; k++)); do
    earlier="${earlier:+$earlier|}${CLI_PARTS[k]}"
  done
  if [ "$i" -le "${#CLI_PARTS[@]}" ]; then
    flags+=(-run "${CLI_PARTS[i - 1]}")
  fi
  if [ -n "$earlier" ]; then
    flags+=(-skip "$earlier")
  fi
}

logs="$(mktemp -d)"
trap 'rm -rf "$logs"' EXIT
pids=()
for ((i = 0; i < ${#solo[@]}; i++)); do
  go test "$@" "${solo[i]}" >"$logs/solo$i" 2>&1 &
  pids+=("$!")
done
# go test with no package would test the current directory instead.
: >"$logs/pkgs"
if [ "${#pkgs[@]}" -gt 0 ]; then
  go test "$@" "${pkgs[@]}" >"$logs/pkgs" 2>&1 &
  pids+=("$!")
fi
for i in "${parts[@]}"; do
  cli_flags "$i"
  go test "$@" "${flags[@]}" "$cli" >"$logs/cli$i" 2>&1 &
  pids+=("$!")
done

# Every run is waited for and printed, and any failure fails the shard.
rc=0
for pid in "${pids[@]}"; do
  wait "$pid" || rc=1
done
cat "$logs/pkgs"
for ((i = 0; i < ${#solo[@]}; i++)); do
  cat "$logs/solo$i"
done
for i in "${parts[@]}"; do
  echo "internal/cli part $i of $((${#CLI_PARTS[@]} + 1)):"
  cat "$logs/cli$i"
done
exit "$rc"
