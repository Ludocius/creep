#!/usr/bin/env bash
# Measures how fast this runner reads a prompt, so the nightly bench skips
# the calibration it cannot finish (#786). GitHub's hosted runners differ: at
# about 530 tokens the pinned 7B reads 39 to 40 tokens/s on a CPU with
# AVX512 and AMX, 24 with AVX512 but no AMX, and 13 to 14 with neither.
# With the haswell library alone, which the nightly loads since #803, three
# processors read 13.6 to 16.8, so none of them calibrated.
# Calibration's first context probe (8 KiB, 5165 tokens) has to be answered
# within the gateway's 5 minutes. That takes about 18 tokens/s over the
# whole probe, or about 22 here, since reading slows by a fifth as the
# prompt grows. min adds a margin: a probe that just fails costs the night's
# results, a skipped calibration only its own figures. A runner over min
# that misses a larger probe is measured, not failed (slowRefusal in
# internal/calibrate).
# Writes tokens_per_second, min_tokens_per_second and calibrate (true or
# false) to GITHUB_OUTPUT.
# The first request also loads the model; Ollama times that apart.
set -euo pipefail

url="${OLLAMA_URL:?}"
bench="${BENCH_MODEL:?}"
out="${GITHUB_OUTPUT:?}"
min=25

fail() { echo "::error::bench-speed: $*" >&2; exit 1; }

reply="$(jq -n --arg m "$bench" --arg p "$(seq -s ' ' 1 160)" \
  '{model: $m, prompt: $p, raw: true, stream: false, options: {num_predict: 1}}' |
  curl -fsS --max-time 600 "$url/api/generate" -d @-)" ||
  fail "$bench did not read a 530-token prompt on this runner"
# A prompt served from the cache or a reply without timings measures nothing.
speed="$(jq -er 'select(.prompt_eval_count >= 256 and .prompt_eval_duration > 0)
  | .prompt_eval_count * 1e9 / .prompt_eval_duration * 10 | floor / 10' <<<"$reply")" ||
  fail "Ollama's reply has no usable prompt timing"

calibrate="$(jq -n --argjson s "$speed" --argjson min "$min" '$s >= $min')"
printf 'tokens_per_second=%s\nmin_tokens_per_second=%s\ncalibrate=%s\n' "$speed" "$min" "$calibrate" >>"$out"
echo "this runner reads $speed prompt tokens/s; calibration needs $min"
if [ "$calibrate" != true ]; then
  echo "::warning title=Slow runner::This runner reads $speed prompt tokens/s and calibration needs $min, so the bench runs without --recalibrate; its results hold no calibration (#786)."
fi
