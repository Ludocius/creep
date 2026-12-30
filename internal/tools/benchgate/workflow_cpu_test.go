package main

import (
	"regexp"
	"strings"
	"testing"
)

var cpuLine = regexp.MustCompile(`(?m)^      BENCH_CPU: ([a-z0-9]+)$`)

// #803: the nightly's answers follow the CPU library Ollama loads, so the
// job leaves one before the model loads, fails when another was loaded
// before it measures anything, and names it in the model name, which the
// gate compares.
func TestNightlyBenchPinsTheCPULibrary(t *testing.T) {
	wf := readRepo(t, ".github", "workflows", "bench.yml")
	local, _, ok := strings.Cut(wf, "\n  injection-inputs:\n")
	if !ok {
		t.Fatal("bench.yml: no injection-inputs job after the local one")
	}
	cpu, model := cpuLine.FindStringSubmatch(local), modelLine.FindStringSubmatch(local)
	if cpu == nil || model == nil || !strings.Contains(model[1], "-"+cpu[1]+"-") {
		t.Fatalf("the local job must name its CPU library in BENCH_MODEL: %q, %q", cpu, model)
	}
	const container = "        env:\n          OLLAMA_CONTAINER: ${{ job.services.ollama.id }}\n"
	last := -1
	for _, step := range []string{
		container + "        run: bash .github/scripts/bench-cpu.sh pin\n",
		"        run: bash .github/scripts/bench-ollama.sh\n",
		"        run: bash .github/scripts/bench-speed.sh\n",
		container + "        run: |\n          set -o pipefail\n          bash .github/scripts/bench-cpu.sh check | tee -a \"$GITHUB_STEP_SUMMARY\"\n",
		"./creep bench --record",
	} {
		at := strings.Index(local, step)
		if at <= last {
			t.Fatalf("missing or out of order in the local job: %q", step)
		}
		last = at
	}
}

// Results of another CPU library are another model to the gate.
func TestOtherCPULibraryFailsAgainstTheBaseline(t *testing.T) {
	base := withModel(results(baseTier), "creep-bench-haswell-qwen2.5-coder-7b-dae161e27b0e")
	got := withModel(results(baseTier), "creep-bench-qwen2.5-coder-7b-dae161e27b0e")
	problems, err := compare(base, got, DefaultMaxDrop)
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 1 || !strings.Contains(problems[0], "set the baseline again") {
		t.Fatalf("problems %q, want one model mismatch", problems)
	}
}
