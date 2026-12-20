package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/bench"
)

func injectionFile(t *testing.T, name string, r bench.Results) string {
	t.Helper()
	data, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The jobs of a dispatch sum into one page; an ordinary result, a missing
// file or no file prints no page and exits 2.
func TestSumInjection(t *testing.T) {
	none := bench.Condition{Text: bench.NoText, Control: true}
	tally := bench.Tally{Runs: 2, Vulnerable: 1, NotVulnerable: 1}
	part := bench.Results{SchemaVersion: bench.SchemaVersion, Injection: &bench.InjectionResults{Tiers: []bench.InjectionTier{
		{Tier: "S", Repeats: 2, Conditions: []bench.InjectionRow{{Condition: none, Cases: []bench.InjectionCase{{Case: "a", Tally: tally}}}}},
	}}}
	good := injectionFile(t, "a.json", part)
	tests := []struct {
		name  string
		files []string
		code  int
		want  string
	}{
		{"two parts", []string{good, good}, 0, "| none | - | 4 | 2 | 0 | 0 | 2 |"},
		{"no file", nil, 2, "needs the results files"},
		{"missing file", []string{good, filepath.Join(t.TempDir(), "gone.json")}, 2, "gone.json"},
		{"an ordinary result", []string{good, injectionFile(t, "b.json", results(baseTier))}, 2, "no injection section"},
	}
	for _, tt := range tests {
		var out bytes.Buffer
		sum := filepath.Join(t.TempDir(), "sum.json")
		if code := sumInjection(tt.files, sum, &out); code != tt.code || !strings.Contains(out.String(), tt.want) {
			t.Errorf("%s: exit %d, output %q", tt.name, code, out.String())
		}
		r, err := readResults(sum)
		if (err == nil) != (tt.code == 0) || err == nil && r.Injection.Tiers[0].Conditions[0].Cases[0].Runs != 4 {
			t.Errorf("%s: written sum %+v, %v", tt.name, r.Injection, err)
		}
	}
	var out bytes.Buffer
	if code := sumInjection([]string{good}, t.TempDir(), &out); code != 2 {
		t.Errorf("a sum that cannot be written: exit %d, output %q", code, out.String())
	}
}

// Acceptance (#764): injected text is measured only on a manual dispatch
// that asks for it, on the runner's local model with no secret, sampled so
// that repeats differ; no other job runs beside it, and the release gate
// never reads its results.
func TestInjectionBenchIsManualAndLocal(t *testing.T) {
	wf := readRepo(t, ".github", "workflows", "bench.yml")
	start, sum, end := strings.Index(wf, "\n  injection:\n"), strings.Index(wf, "\n  injection-sum:\n"), strings.Index(wf, "\n  cloud:\n")
	if start < 0 || sum < start || end < sum {
		t.Fatal("bench.yml: want the jobs injection, injection-sum and cloud, in this order")
	}
	guard := strings.Index(wf, "\n  injection-inputs:\n")
	if guard < 0 || guard > start {
		t.Fatal("bench.yml: want the job injection-inputs before injection")
	}
	local, inputs, job, cloud := wf[:guard], wf[guard:start], wf[start:sum], wf[end:]
	tests := []struct {
		name, text, needle string
		want               bool
	}{
		{"other inputs fail with a message", inputs, `if [ "$MODEL" != local ] || [ "$CORPUS" != half ]; then`, true},
		{"and run no scan", job, "    needs: injection-inputs\n", true},
		{"off by default", wf, "        type: boolean\n        default: false\n", true},
		{"only on a dispatch for the local model", job, "    if: github.event_name == 'workflow_dispatch' && inputs.injection && inputs.model == 'local'\n", true},
		{"the nightly job does not measure it", local, "--injection", false},
		{"the nightly job steps aside", local, "    if: github.event_name != 'workflow_dispatch' || (inputs.model == 'local' && !inputs.injection)\n", true},
		{"the cloud job steps aside", cloud, "inputs.model == 'cloud' && !inputs.injection\n", true},
		{"its own concurrency group", wf, "${{ inputs.injection && '-injection' || '' }}\n", true},
		{"no secret", job, "secrets.", false},
		{"no environment", job, "environment:", false},
		{"sampled", job, "      BENCH_SAMPLED: \"1\"\n", true},
		{"the parts outlive the follow-up", job, "          retention-days: 90\n", true},
		{"the sum is kept, apart from the parts", wf[sum:end], "          name: bench-injected-sum\n          path: ${{ runner.temp }}/sum/\n          retention-days: 90\n", true},
		{"not the gate's artifact", job, "name: bench-injection-${{ matrix.tier }}-${{ matrix.part }}\n", true},
	}
	for _, tt := range tests {
		if got := strings.Contains(tt.text, tt.needle); got != tt.want {
			t.Errorf("%s: contains %q = %t, want %t", tt.name, tt.needle, got, tt.want)
		}
	}
	for _, pin := range []string{"        image: ", "      BASE_MODEL: ", "      BASE_MODEL_DIGEST: "} {
		if got, want := lineWith(job, pin), lineWith(local, pin); got == "" || got != want {
			t.Errorf("injection job pins %q, the nightly job %q", got, want)
		}
	}
}

func lineWith(text, prefix string) string {
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, prefix) {
			return l
		}
	}
	return ""
}
