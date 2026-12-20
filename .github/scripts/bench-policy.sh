#!/usr/bin/env bash
# Writes the creep policy for a bench run (#36) to the file named by $1, from
# BENCH_CONTRACT, BENCH_ENDPOINT and BENCH_MODEL. Each value is checked
# against a closed pattern first, so no value can add a YAML key, an
# egress.allow entry or a consent of its own: the policy is the only layer
# that grants consent (ADR 0030 amendment, threat model B6). http:// is
# accepted only for 127.0.0.1, the runner's own Ollama.
set -euo pipefail

out="${1:?usage: bench-policy.sh <policy file>}"
contract="${BENCH_CONTRACT:-}"
endpoint="${BENCH_ENDPOINT:-}"
model="${BENCH_MODEL:-}"

fail() { echo "::error::bench-policy: $*" >&2; exit 2; }

case "$contract" in
  openai | anthropic) ;;
  *) fail "BENCH_CONTRACT must be openai or anthropic" ;;
esac
[[ "$model" =~ ^[A-Za-z0-9._:/@-]{1,128}$ ]] || fail "BENCH_MODEL must be 1 to 128 of A-Z a-z 0-9 . _ : / @ -"

label='[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?'
https_re="^https://(${label}(\.${label})+)(:([0-9]{1,5}))?(/[A-Za-z0-9._~/-]*)?$"
local_re='^http://127\.0\.0\.1:([0-9]{1,5})(/[A-Za-z0-9._~/-]*)?$'
if [[ "$endpoint" =~ $https_re ]]; then
  host="${BASH_REMATCH[1]}"
  port="${BASH_REMATCH[6]}"
  allow="$host${port:+:$port}"
  origin="https://$allow"
  # Workflow logs are public: a cloud endpoint (a private gateway or
  # resource host) is masked for the rest of the job and never printed
  # (v0.3 release review L2, threat model B6).
  echo "::add-mask::$endpoint"
  echo "::add-mask::$host"
  shown="a cloud endpoint (masked)"
elif [[ "$endpoint" =~ $local_re ]]; then
  allow="127.0.0.1:${BASH_REMATCH[1]}"
  origin="http://$allow"
  shown="$origin"
else
  fail "BENCH_ENDPOINT must be an https:// URL with a lowercase DNS name, or http://127.0.0.1:<port>"
fi

# A run longer than creep's default limits (2 h, 500 calls) names its own.
budget=""
if [ -n "${BENCH_MAX_SECONDS:-}${BENCH_MAX_CALLS:-}" ]; then
  [[ "${BENCH_MAX_SECONDS:-}" =~ ^[1-9][0-9]{0,4}$ ]] || fail "BENCH_MAX_SECONDS must be a whole number of seconds, up to 5 digits"
  [[ "${BENCH_MAX_CALLS:-}" =~ ^[1-9][0-9]{0,4}$ ]] || fail "BENCH_MAX_CALLS must be a whole number, up to 5 digits"
  budget="  budget: { max_seconds: $BENCH_MAX_SECONDS, max_calls: $BENCH_MAX_CALLS }"
fi

umask 077
cat >"$out" <<POLICY
defaults:
  model: { contract: "$contract", endpoint: "$endpoint", name: "$model" }
  egress: { allow: ["$allow"] }
$budget
consent: ["$origin"]
POLICY
echo "bench-policy: $contract model $model at $shown"
