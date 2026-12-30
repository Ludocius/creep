#!/usr/bin/env bash
# Usage: bench-cpu.sh pin|check
#
# Makes the nightly bench compute the same way on every hosted runner (#803).
# Ollama ships one CPU library per processor family and loads the best one
# the runner has, and the pinned model answers some prompts differently with
# each: six runs with sapphirerapids agree on every count, and those with
# icelake or zen4 differ from them (ADR 0030). BENCH_CPU names the one every runner can load.
#   pin    removes the others from the service container OLLAMA_CONTAINER,
#          before Ollama loads the model. The container ends with the job.
#   check  fails unless Ollama's log says it loaded BENCH_CPU and nothing
#          else, so a run on another library never uploads results.
# BENCH_MODEL has to name the library, because the gate compares a baseline
# only with results of the same model name.
set -euo pipefail

cpu="${BENCH_CPU:?}"
container="${OLLAMA_CONTAINER:?}"
model="${BENCH_MODEL:?}"
dir=/usr/lib/ollama
cpuinfo="${CPUINFO:-/proc/cpuinfo}"

fail() { echo "::error::bench-cpu: $*" >&2; exit 1; }

[[ "$cpu" =~ ^[a-z0-9]+$ ]] || fail "BENCH_CPU '$cpu' is not a library name"
[[ "$model" == *"-$cpu-"* ]] || fail "BENCH_MODEL '$model' must name the CPU library $cpu"

case "${1:-}" in
pin)
  # Without this, Ollama would load no library and fail later, unnamed.
  if [ "$cpu" = haswell ] && ! grep -qw avx2 "$cpuinfo"; then
    fail "this runner has no AVX2, which the CPU library haswell needs; dispatch the bench again"
  fi
  docker exec "$container" test -f "$dir/libggml-cpu-$cpu.so" ||
    fail "the Ollama image has no CPU library $cpu"
  docker exec "$container" find "$dir" -name 'libggml-cpu-*.so' ! -name "libggml-cpu-$cpu.so" -delete
  left="$(docker exec "$container" find "$dir" -name 'libggml-cpu-*.so')"
  [ "$left" = "$dir/libggml-cpu-$cpu.so" ] || fail "the container still has: $left"
  echo "Ollama can load the CPU library $cpu only"
  ;;
check)
  log="$(docker logs "$container" 2>&1)"
  loaded="$(sed -n 's/.*loaded CPU backend from [^ ]*libggml-cpu-\([a-z0-9]*\)\.so.*/\1/p' <<<"$log" | sort -u | paste -sd ' ' -)"
  [ "$loaded" = "$cpu" ] || fail "Ollama loaded '${loaded:-no CPU library}', want $cpu: these results could not be compared"
  processor="$(sed -n 's/^model name[[:space:]]*: //p' "$cpuinfo" | sort -u | head -n 1)"
  extra="$(grep -owE 'avx512f|amx_int8' "$cpuinfo" | sort -u | paste -sd ' ' - || true)"
  echo "CPU library $loaded on ${processor:-an unnamed processor} (left unused: ${extra:-no avx512f or amx_int8})"
  ;;
*) fail "usage: bench-cpu.sh pin|check" ;;
esac
