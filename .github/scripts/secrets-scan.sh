#!/usr/bin/env bash
# Runs gitleaks for the required secrets check (#513). On a pull request it
# scans only the pull request's commits (BASE_SHA..HEAD_SHA), so a flagged
# commit on another branch cannot fail an unrelated pull request; on a push
# to main it scans the history of the pushed commit. The weekly run
# (schedule or workflow_dispatch, #524) scans `git log --all`, every ref the
# full checkout fetched, so a branch that never gets a pull request is
# scanned too; it runs main's copy of this script, which a pull request
# cannot edit before review. Every mode passes --remerge-diff (see below).
# Env: GITLEAKS (the verified binary), EVENT_NAME, and on pull_request
# BASE_SHA and HEAD_SHA. Exit 0: clean; 1: a secret; 2: a bad input, so the
# check never passes on an empty or invalid SHA (a head already in the base
# leaves no commits to scan, which passes).
set -euo pipefail

fail() { echo "secrets-scan: $*" >&2; exit 2; }

gitleaks="${GITLEAKS:-}"
[ -x "$gitleaks" ] || fail "GITLEAKS is not an executable file"

# commit NAME VALUE fails unless VALUE is a full SHA of a commit in the clone.
# The value is never printed: it reaches the log only through GitHub.
commit() {
  [[ $2 =~ ^[0-9a-f]{40}([0-9a-f]{24})?$ ]] || fail "$1 is not a full commit SHA"
  git cat-file -e "$2^{commit}" 2>/dev/null || fail "$1 is not a commit in this clone"
}

case "${EVENT_NAME:-}" in
  pull_request)
    commit BASE_SHA "${BASE_SHA:-}"
    commit HEAD_SHA "${HEAD_SHA:-}"
    range="$BASE_SHA..$HEAD_SHA"
    ;;
  push) range=HEAD ;;
  schedule | workflow_dispatch) range=--all ;;
  *) fail "unexpected event; want pull_request, push, schedule or workflow_dispatch" ;;
esac

# git log -p shows no diff for a merge, so a secret added only in a merge's
# resolution went unscanned. --remerge-diff (git >= 2.36) diffs a merge
# against git's own automatic merge of its parents, so it shows only what
# the merge itself added; -m would diff against each parent and report the
# base's commits as the pull request's own whenever it merges main (#513).
# gitleaks splits --log-opts on spaces; range never holds one.
exec "$gitleaks" git --redact --verbose --exit-code 1 --log-opts="--remerge-diff $range" .
