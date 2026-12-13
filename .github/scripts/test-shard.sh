#!/usr/bin/env bash
# Runs go test over one shard of the module (#512), so CI can split the test
# run of each OS across two required jobs and make check can run the serial
# internal/cli tests as several processes at once.
#
# usage: test-shard.sh all|1|2 [go test flags...]
#
# Two packages are split by top-level test name, in parts that each run as
# a go test process of their own: part i runs the tests the i-th pattern
# matches and no earlier pattern does, and the last part runs every test no
# pattern matches, so a renamed or new test still runs once.
#   - internal/cli (CLI_PARTS): its scan tests change the working directory
#     and the environment (scanRepo, isolateUserConfig: a scan reads both),
#     so they cannot call t.Parallel; separate processes each have their own.
#   - internal/sandbox (SANDBOX_PARTS): its real-engine tests mostly wait on
#     Docker. Part 1 runs in shard 1 and part 2 in shard 2, on separate
#     runners and engines, because creep clean (TestRealCleanRemovesNetworks)
#     removes every creep resource on its engine; "all" runs the two parts
#     one after the other for the same reason.
# Every other package runs in shard 1 when SHARD1 lists it and in shard 2
# otherwise. Each set is built as the complement of the others, so shards 1
# and 2 together run every package of go list ./... and every internal/cli
# and internal/sandbox test, once (ciscripts TestTestShardCoversEverything).
# "all" runs everything, as make check does locally.
#
# It keeps to bash 3.2, macOS's bash: no mapfile, no nameref, and no
# expansion of an array that may be empty, which bash before 4.4 calls
# unbound under set -u.
set -euo pipefail

shard="${1-}"
[ "$#" -gt 0 ] && shift

# Packages that are CPU-heavy under -race; shard 1 also runs the static
# checks, so it gets them and no internal/cli part.
SHARD1=(internal/redact internal/reader internal/gateway internal/calibrate)
# Name patterns of the split packages' parts; the last part takes the rest.
CLI_PARTS=('^Test[A-D]' '^Test[E-P]' '^Test(R|Scan[A-E])')
SANDBOX_PARTS=('^TestReal(NetworkIsolated|TestAppsBuild|HostReachWithoutInhibit|BuildIsOffline)$')
# The parts each shard runs, numbered from 1.
case "$shard" in
  all) cli_parts=(1 2 3 4) sandbox_parts=(1 2) ;;
  1) cli_parts=() sandbox_parts=(1) ;;
  2) cli_parts=(1 2 3 4) sandbox_parts=(2) ;;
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
sandbox="$module/internal/sandbox"

# listed reports whether package $1 is one of the module paths $2...
listed() {
  local want="$1" p
  shift
  for p in "$@"; do
    [ "$want" = "$module/$p" ] && return 0
  done
  return 1
}

# A listed package go list no longer reports would leave a shard unbalanced
# and the list stale: refuse it.
for p in "${SHARD1[@]}" internal/sandbox internal/cli; do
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
for p in "${all[@]}"; do
  [ "$p" = "$cli" ] || [ "$p" = "$sandbox" ] && continue
  case "$shard" in
    1) listed "$p" "${SHARD1[@]}" || continue ;;
    2) listed "$p" "${SHARD1[@]}" && continue ;;
  esac
  pkgs+=("$p")
done

# part_flags sets flags to the -run/-skip flags of part $1 of the split
# whose patterns are $2...
part_flags() {
  local i="$1" earlier="" k
  shift
  flags=()
  for ((k = 1; k < i && k <= $#; k++)); do
    earlier="${earlier:+$earlier|}${!k}"
  done
  if [ "$i" -le "$#" ]; then
    flags+=(-run "${!i}")
  fi
  if [ -n "$earlier" ]; then
    flags+=(-skip "$earlier")
  fi
}

logs="$(mktemp -d)"
trap 'rm -rf "$logs"' EXIT
pids=()
# The sandbox parts of one shard share an engine, so they run in turn.
(
  rc=0
  for i in "${sandbox_parts[@]}"; do
    part_flags "$i" "${SANDBOX_PARTS[@]}"
    go test "$@" "${flags[@]}" "$sandbox" >"$logs/sandbox$i" 2>&1 || rc=1
  done
  exit "$rc"
) &
pids+=("$!")
# go test with no package would test the current directory instead.
: >"$logs/pkgs"
if [ "${#pkgs[@]}" -gt 0 ]; then
  go test "$@" "${pkgs[@]}" >"$logs/pkgs" 2>&1 &
  pids+=("$!")
fi
for ((j = 0; j < ${#cli_parts[@]}; j++)); do
  i="${cli_parts[j]}"
  part_flags "$i" "${CLI_PARTS[@]}"
  go test "$@" "${flags[@]}" "$cli" >"$logs/cli$i" 2>&1 &
  pids+=("$!")
done

# Every run is waited for and printed, and any failure fails the shard.
rc=0
for pid in "${pids[@]}"; do
  wait "$pid" || rc=1
done
cat "$logs/pkgs"
for i in "${sandbox_parts[@]}"; do
  echo "internal/sandbox part $i of $((${#SANDBOX_PARTS[@]} + 1)):"
  cat "$logs/sandbox$i"
done
for ((j = 0; j < ${#cli_parts[@]}; j++)); do
  i="${cli_parts[j]}"
  echo "internal/cli part $i of $((${#CLI_PARTS[@]} + 1)):"
  cat "$logs/cli$i"
done
exit "$rc"
