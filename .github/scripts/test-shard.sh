#!/usr/bin/env bash
# Runs go test over one shard of the module (#512), so CI can split the test
# run of each OS across two required jobs and make check can run the serial
# internal/cli tests as several processes at once.
#
# usage: test-shard.sh all|1|2 [go test flags...]
#
# Four packages are split by top-level test name, in parts that each run as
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
#   - internal/redact (REDACT_PARTS) and internal/calibrate
#     (CALIBRATE_PARTS): CPU-heavy under -race. As one
#     process each they took 237-353 s (redact) and 236-363 s (calibrate) of
#     the 600 s -timeout on ubuntu-latest (six main runs, 2026-12-14), up to
#     the share below (#607). Each part is its own process with its own
#     timeout; the named tests are the heaviest under -race -parallel 1
#     (redact: SplitPrivateKey 150 s, KeyBodyWindows 132 s, SplitLiteralKey
#     124 s, KeyWindowsInCalls 123 s, then HostPathSparesNoRandomToken to
#     CodeLikeSparesRandomTokens 69-31 s, of 813 s; calibrate: ContextProbeRefusals
#     249 s, CacheKeyedOnModelEnvValues 185 s, ProbesPassRedactionUnchanged
#     112 s, RunReplayIsDeterministic 96 s, then RunOutcomes to
#     StabilityFeedsCalibration 52-28 s, of 979 s). Split this way, in shard 1
#     on ubuntu-latest (PR #629, run 49240129571), the parts took 103-208 s
#     (redact, then in three parts) and 85-224 s (calibrate), at most 37 %
#     of the -timeout. #608 (PR #631) makes redact about 45 % slower under
#     -race (302 s to 444 s alone in docker), so redact has a fourth part.
#     A shard's CPUs are saturated, so more parts in one shard stop helping:
#     on a slow runner (run 49241442995) shard 1 with every part of both
#     took 6.7 min and calibrate's last part 343 s (57 %). Shard 1 runs all
#     redact parts and calibrate's two single-goroutine chains (parts 1-2);
#     shard 2 runs the other calibrate parts beside the internal/cli parts.
#     So laid out (run 49242962954) the redact parts took 114-217 s and the
#     calibrate parts 102-240 s, at most 40 % of the -timeout, in shards of
#     4.7 and 5.2 min. Calibrate's last part then grew to 216-334 s in
#     shard 2 (six main runs, 2026-12-14), most of it cache tests that each
#     measured the same first calibration again; they now share one
#     (calibrate warmCache, #646), which halves that part's work under -race.
# Every other package runs in shard 1 when SHARD1 lists it and in shard 2
# otherwise. Each set is built as the complement of the others, so shards 1
# and 2 together run every package of go list ./... and every test of a split
# package, once (ciscripts TestTestShardCoversEverything). "all" runs
# everything, as make check does locally.
#
# A go test process that reports a package time over TIME_SHARE percent of
# the -timeout fails the shard (#607), so a package that grows towards its
# timeout fails with a clear message before it times out like a flake:
# split it here or move heavy single-goroutine tests behind skipUnderRace.
# In CI, where GITHUB_STEP_SUMMARY names the job summary, every package's
# share of the -timeout is appended to it, largest first, so the trend shows
# before a shard fails (#682).
# The share follows the -timeout, so a machine slower than CI's runners
# passes a longer one (make check TEST_TIMEOUT=20m).
#
# It keeps to bash 3.2, macOS's bash: no mapfile, no nameref, and no
# expansion of an array that may be empty, which bash before 4.4 calls
# unbound under set -u.
set -euo pipefail

shard="${1-}"
[ "$#" -gt 0 ] && shift

# Packages that are CPU-heavy under -race; shard 1 also runs the static
# checks, so it gets them, and shard 2 the internal/cli parts.
SHARD1=(internal/reader internal/gateway)
# Name patterns of the split packages' parts; the last part takes the rest.
CLI_PARTS=('^Test[A-D]' '^Test[E-P]' '^Test(R|Scan[A-E])')
SANDBOX_PARTS=('^TestReal(NetworkIsolated|TestAppsBuild|HostReachWithoutInhibit|BuildIsOffline)$')
# TestJoinedProseSparesNoRandomToken is #608's random-token property test,
# named here before it lands so it starts out of redact's last part.
REDACT_PARTS=('^TestRedact(SplitPrivateKey|KeyWindowsInCalls)$' '^TestRedact(KeyBodyWindows|SplitLiteralKey)$'
  '^Test(HostPathSparesNoRandomToken|FileStopsInsideCraftedFile|FileNeverAddsNewlines|CodeLikeSparesRandomTokens|JoinedProseSparesNoRandomToken)$')
CALIBRATE_PARTS=('^TestContextProbeRefusals$' '^TestCacheKeyedOnModelEnvValues$' '^Test(ProbesPassRedactionUnchanged|RunReplayIsDeterministic)$'
  '^Test(RunOutcomes|NewerCacheVersionFailsClosed|TaskPromptHoldsNoAnswerKey|RunCallOrder|LiveCalibrationReplay|StabilityFeedsCalibration)$')
# The largest share of the -timeout, in percent, one package may take in
# one go test process (#607).
TIME_SHARE=60
# The parts each shard runs, numbered from 1; the other split packages'
# lists are words, so an empty one needs no empty array.
case "$shard" in
  all) sandbox_parts=(1 2) redact_parts='1 2 3 4' calibrate_parts='1 2 3 4 5' cli_parts='1 2 3 4' ;;
  1) sandbox_parts=(1) redact_parts='1 2 3 4' calibrate_parts='1 2' cli_parts='' ;;
  2) sandbox_parts=(2) redact_parts='' calibrate_parts='3 4 5' cli_parts='1 2 3 4' ;;
  *)
    echo "usage: test-shard.sh all|1|2 [go test flags...]; unknown shard \"$shard\"" >&2
    exit 2
    ;;
esac

# duration_seconds prints Go duration $1 in whole seconds; it accepts only
# whole h, m and s units (10m, 1h30m, 90s) and 0, and fails on anything else.
duration_seconds() {
  local rest="$1" total=0 n re='^([0-9]{1,6})([hms])(.*)$'
  if [ "$rest" = 0 ]; then
    echo 0
    return 0
  fi
  [ -n "$rest" ] || return 1
  while [ -n "$rest" ]; do
    [[ $rest =~ $re ]] || return 1
    n=$((10#${BASH_REMATCH[1]}))
    case "${BASH_REMATCH[2]}" in
      h) n=$((n * 3600)) ;;
      m) n=$((n * 60)) ;;
    esac
    rest="${BASH_REMATCH[3]}"
    total=$((total + n))
  done
  echo "$total"
}

# The -timeout of the go test flags, go test's 10m when none is given; 0
# turns the timeout off, and the time check with it.
timeout=10m
next=0
for a in "$@"; do
  if [ "$next" = 1 ]; then
    timeout="$a" next=0
    continue
  fi
  case "$a" in
    -timeout | --timeout) next=1 ;;
    -timeout=* | --timeout=*) timeout="${a#*=}" ;;
  esac
done
if ! limit="$(duration_seconds "$timeout")"; then
  echo "test-shard.sh: cannot read -timeout \"$timeout\"; use whole h, m and s units such as 10m" >&2
  exit 2
fi

# Assignments, not process substitution, so a failed go list fails the run.
module="$(go list -m)"
list="$(go list ./...)"
all=()
while IFS= read -r line; do
  [ -n "$line" ] && all+=("$line")
done <<<"$list"
cli="$module/internal/cli"
sandbox="$module/internal/sandbox"
redact="$module/internal/redact"
calibrate="$module/internal/calibrate"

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
for p in "${SHARD1[@]}" internal/sandbox internal/cli internal/redact internal/calibrate; do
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
  case "$p" in "$cli" | "$sandbox" | "$redact" | "$calibrate") continue ;; esac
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
gotest=("$@")
pids=()
# Each parts entry is "<log name> <package> <part> <parts>", in print order.
parts=()

# run_parts starts parts $3 (words) of split package $2, logged as
# $1<part>, each as a go test process of its own; its name patterns are $4...
run_parts() {
  local name="$1" pkg="$2" want="$3" i n
  shift 3
  n=$(($# + 1))
  for i in $want; do
    part_flags "$i" "$@"
    go test ${gotest[@]+"${gotest[@]}"} "${flags[@]}" "$pkg" >"$logs/$name$i" 2>&1 &
    pids+=("$!")
    parts+=("$name$i ${pkg#"$module"/} $i $n")
  done
}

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
for i in "${sandbox_parts[@]}"; do
  parts+=("sandbox$i internal/sandbox $i $((${#SANDBOX_PARTS[@]} + 1))")
done
# go test with no package would test the current directory instead.
: >"$logs/pkgs"
if [ "${#pkgs[@]}" -gt 0 ]; then
  go test "$@" "${pkgs[@]}" >"$logs/pkgs" 2>&1 &
  pids+=("$!")
fi
run_parts redact "$redact" "$redact_parts" "${REDACT_PARTS[@]}"
run_parts calibrate "$calibrate" "$calibrate_parts" "${CALIBRATE_PARTS[@]}"
run_parts cli "$cli" "$cli_parts" "${CLI_PARTS[@]}"

# Every run is waited for and printed, and any failure fails the shard.
rc=0
for pid in "${pids[@]}"; do
  wait "$pid" || rc=1
done
cat "$logs/pkgs"
for entry in "${parts[@]}"; do
  read -r log name i n <<<"$entry"
  echo "$name part $i of $n:"
  cat "$logs/$log"
done

# over_share prints every package of log $1 whose reported time passes
# TIME_SHARE percent of the -timeout; it fails when it prints one.
over_share() {
  local line ms over=0 re='^(ok|FAIL)[[:space:]]+([^[:space:]]+)[[:space:]]+([0-9]{1,9})\.([0-9]{3})s'
  while IFS= read -r line; do
    [[ $line =~ $re ]] || continue
    ms=$((10#${BASH_REMATCH[3]} * 1000 + 10#${BASH_REMATCH[4]}))
    if [ $((ms * 100)) -gt $((limit * 1000 * TIME_SHARE)) ]; then
      echo "test-shard.sh: ${BASH_REMATCH[2]} took ${BASH_REMATCH[3]}.${BASH_REMATCH[4]}s in one go test process, over $TIME_SHARE% of the ${limit}s -timeout (#607); split its tests in test-shard.sh or move heavy single-goroutine tests behind skipUnderRace; on a machine slower than CI, raise TEST_TIMEOUT" >&2
      over=1
    fi
  done <"$1"
  return "$over"
}

# share_rows prints, for each package of log $1 (run as $2), its time's share
# of the -timeout in tenths of a percent, a tab and a job summary table row.
# Only a plain package path makes a row, so no name can break the table.
share_rows() {
  local line tenths re='^(ok|FAIL)[[:space:]]+([A-Za-z0-9._/~-]+)[[:space:]]+([0-9]{1,9})\.([0-9]{3})s'
  while IFS= read -r line; do
    [[ $line =~ $re ]] || continue
    tenths=$(((10#${BASH_REMATCH[3]} * 1000 + 10#${BASH_REMATCH[4]}) / limit))
    printf '%d\t| `%s` | %s | %s.%s s | %d.%d %% |\n' "$tenths" "${BASH_REMATCH[2]#"$module"/}" "$2" \
      "${BASH_REMATCH[3]}" "${BASH_REMATCH[4]}" $((tenths / 10)) $((tenths % 10))
  done <"$1"
}

# write_summary appends every package's share of the -timeout, largest
# first, to the job summary (#682).
write_summary() {
  local entry log name i n
  {
    echo "### Test time, shard $shard: share of the ${limit}s -timeout per package (over $TIME_SHARE % fails, #607)"
    echo
    if [ "$limit" = 0 ]; then
      echo "-timeout 0: no limit, so no share."
      return 0
    fi
    echo "| Package | Process | Time | Share |"
    echo "| --- | --- | --- | --- |"
    {
      share_rows "$logs/pkgs" shared
      for entry in "${parts[@]}"; do
        read -r log name i n <<<"$entry"
        share_rows "$logs/$log" "part $i of $n"
      done
    } | sort -k1,1nr | cut -f2-
  } >>"$GITHUB_STEP_SUMMARY"
}

if [ -n "${GITHUB_STEP_SUMMARY-}" ] && ! write_summary; then
  echo "test-shard.sh: cannot write the job summary" >&2
  rc=1
fi

if [ "$limit" -gt 0 ]; then
  for f in "$logs"/*; do
    over_share "$f" || rc=1
  done
fi
exit "$rc"
