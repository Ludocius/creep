package main

import (
	"strings"
	"testing"
)

// Acceptance (#751): the nightly and a default dispatch run the fixed half,
// and no pull request starts a live bench (maintainer, 2026-12-20); a dispatch may choose full, whose results go out under
// another artifact name the release gate never reads, and are not gated.
func TestNightlyBenchRunsTheHalf(t *testing.T) {
	wf := readRepo(t, ".github", "workflows", "bench.yml")
	start := strings.Index(wf, "\n  cloud:\n")
	if start < 0 {
		t.Fatal("bench.yml: no cloud job")
	}
	local, cloud := wf[:start], wf[start:]
	latest := readRepo(t, ".github", "scripts", "bench-latest.sh")
	tests := []struct {
		name, text, needle string
		want               bool
	}{
		{"runs nightly", wf, "\n  schedule:\n", true},
		{"runs on a dispatch", wf, "\n  workflow_dispatch:\n", true},
		{"never on a pull request", wf, "\n  pull_request", false},
		{"dispatch offers half and full, half first", wf, "      corpus:\n", true},
		{"dispatch choices", wf, "        options: [half, full]\n        default: half\n", true},
		{"local defaults to the half", local, "      BENCH_CORPUS: ${{ inputs.corpus || 'half' }}\n", true},
		{"local runs the chosen set", local, `--corpus "$BENCH_CORPUS"`, true},
		{"local gives each set its time, enough on a slow runner (#786)", local, "      BENCH_MAX_SECONDS: ${{ inputs.corpus == 'full' && '17400' || '14400' }}\n", true},
		{"only the full corpus gets more calls than the default", local, "      BENCH_MAX_CALLS: ${{ inputs.corpus == 'full' && '5000' || '500' }}\n", true},
		{"cloud keeps the default budget", cloud, "BENCH_MAX_", false},
		{"local never hard-codes full", local, "--corpus full", false},
		{"only a half run uploads bench-local", local, "name: ${{ env.BENCH_CORPUS == 'half' && 'bench-local' || 'bench-local-full' }}\n", true},
		{"no unconditional bench-local upload", local, "name: bench-local\n", false},
		{"only a half run is gated", local, "      - name: Regression gate\n        if: env.BENCH_CORPUS == 'half'\n", true},
		{"cloud defaults to the half", cloud, "      BENCH_CORPUS: ${{ inputs.corpus || 'half' }}\n", true},
		{"cloud runs the chosen set", cloud, `--corpus "$BENCH_CORPUS"`, true},
		{"the release gate reads bench-local only", latest, `select(.name == "bench-local" and .expired == false)`, true},
		{"the release gate never reads the full corpus", latest, "bench-local-full", false},
	}
	for _, tt := range tests {
		if got := strings.Contains(tt.text, tt.needle); got != tt.want {
			t.Errorf("%s: contains %q = %t, want %t", tt.name, tt.needle, got, tt.want)
		}
	}
	// The input reaches the shell only through env, never interpolated in
	// a run block, so a dispatch value cannot inject a command.
	if strings.Contains(wf, "--corpus ${{") {
		t.Error("bench.yml interpolates the corpus input into a command")
	}
}
