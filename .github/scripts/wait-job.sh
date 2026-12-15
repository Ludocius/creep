#!/usr/bin/env bash
# Usage: wait-job.sh <job> <seconds>
#
# Waits until the job named <job> of this workflow run has finished, at most
# <seconds>, and exits 0 only when it succeeded (#685, ADR 0044). The release
# workflow's jobs in the `release` environment all need the same jobs, so one
# approval starts them together; this keeps their order: release builds only
# after the package-token preflight succeeded, and package-repos reads the
# App key only after package-verify succeeded.
#
# It reads the latest attempt of each job of this run (GITHUB_REPOSITORY,
# GITHUB_RUN_ID) with gh and GH_TOKEN (actions: read). Any conclusion but
# success fails, a skipped or cancelled job included; a job not listed yet is
# waited for; two jobs with the name fail; a failed read is retried until the
# time is up, which fails. WAIT_JOB_INTERVAL sets the seconds between reads
# (default 15).
set -euo pipefail

job="${1:-}"
limit="${2:-}"
interval="${WAIT_JOB_INTERVAL:-15}"

[[ "$job" =~ ^[a-z][a-z0-9-]{0,63}$ ]] || { echo "::error::wait-job: the job name must be a lowercase job key" >&2; exit 2; }
[[ "$limit" =~ ^[1-9][0-9]{0,5}$ ]] || { echo "::error::wait-job: the time limit must be 1 to 999999 seconds" >&2; exit 2; }
[[ "$interval" =~ ^[1-9][0-9]{0,3}$ ]] || { echo "::error::wait-job: WAIT_JOB_INTERVAL must be 1 to 9999 seconds" >&2; exit 2; }
[[ "${GITHUB_REPOSITORY:-}" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]] || { echo "::error::wait-job: GITHUB_REPOSITORY is not owner/name" >&2; exit 2; }
[[ "${GITHUB_RUN_ID:-}" =~ ^[0-9]{1,20}$ ]] || { echo "::error::wait-job: GITHUB_RUN_ID is not a number" >&2; exit 2; }

# "<status> <conclusion>" of the job named $job, conclusion "none" while it
# runs. gh's --jq takes no arguments, so the name is spliced in; the check
# above leaves it only lowercase letters, digits and dashes.
query="[.jobs[] | select(.name == \"$job\")] | if length == 0 then \"missing\" elif length > 1 then \"ambiguous\" else \"\\(.[0].status) \\(.[0].conclusion // \"none\")\" end"
# A read count, not a clock: bash's SECONDS counts whole seconds, so a
# deadline gave a varying number of reads (#690 tester T1). Reads happen at
# 0, interval, 2*interval... up to limit.
reads=$((limit / interval + 1))
while :; do
  reads=$((reads - 1))
  state="$(gh api "repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/jobs?filter=latest&per_page=100" \
    --jq "$query" 2>/dev/null)" || state="unreadable"
  case "$state" in
  "completed success")
    echo "wait-job: $job succeeded"
    exit 0
    ;;
  completed\ *)
    echo "::error::wait-job: $job ended with ${state#completed }, not success; nothing after it runs" >&2
    exit 1
    ;;
  ambiguous)
    echo "::error::wait-job: this run has more than one job named $job" >&2
    exit 1
    ;;
  esac
  if ((reads <= 0)); then
    echo "::error::wait-job: $job did not succeed within ${limit}s (last state: $(printf '%s' "$state" | LC_ALL=C tr -c '[:alnum:]_ -' '?'))" >&2
    exit 1
  fi
  sleep "$interval"
done
