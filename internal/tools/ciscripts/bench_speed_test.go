package ciscripts

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const benchSpeed = "../../../.github/scripts/bench-speed.sh"

// #786: only a runner measured too slow for calibration's first context
// probe skips it, with a visible warning that names the speed. A runner
// that could not be measured fails the step instead of guessing.
func TestBenchSpeed(t *testing.T) {
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq not installed; the hosted runners have it")
	}
	reply := func(count, ns string) string {
		return `{"prompt_eval_count":` + count + `,"prompt_eval_duration":` + ns + `}`
	}
	tests := []struct {
		name, reply, curlExit string
		code                  int
		output, want          string
	}{
		{"AVX512 and AMX (run 51022692742)", reply("528", "13103700000"), "0", 0, "tokens_per_second=40.2\nmin_tokens_per_second=25\ncalibrate=true\n", "reads 40.2 prompt tokens/s"},
		{"AVX512 without AMX (run 52162452840)", reply("531", "21939260000"), "0", 0, "tokens_per_second=24.2\nmin_tokens_per_second=25\ncalibrate=false\n", "::warning title=Slow runner::This runner reads 24.2"},
		{"neither (run 52087566827)", reply("528", "39900000000"), "0", 0, "tokens_per_second=13.2\nmin_tokens_per_second=25\ncalibrate=false\n", "::warning title=Slow runner::This runner reads 13.2"},
		{"exactly the minimum", reply("500", "20000000000"), "0", 0, "tokens_per_second=25\nmin_tokens_per_second=25\ncalibrate=true\n", "calibration needs 25"},
		{"just under it", reply("500", "20080000000"), "0", 0, "tokens_per_second=24.9\nmin_tokens_per_second=25\ncalibrate=false\n", "::warning"},
		{"prompt served from the cache", reply("1", "1000000"), "0", 1, "", "no usable prompt timing"},
		{"zero duration", reply("528", "0"), "0", 1, "", "no usable prompt timing"},
		{"no timings", `{"response":"x"}`, "0", 1, "", "no usable prompt timing"},
		{"not JSON", "<html>", "0", 1, "", "no usable prompt timing"},
		{"empty reply", "", "0", 1, "", "no usable prompt timing"},
		{"no answer in time", "", "28", 1, "", "did not read a 530-token prompt"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			bin := fakes(t, map[string]string{"curl": "#!/bin/sh\ncat >\"$REQUEST\"\nprintf '%s' \"$REPLY\"\nexit $CURL_EXIT\n"})
			output, request := filepath.Join(dir, "output"), filepath.Join(dir, "request")
			r := runBash(t, benchSpeed, dir, bin, map[string]string{
				"OLLAMA_URL": "http://127.0.0.1:1", "BENCH_MODEL": "bench-model", "GITHUB_OUTPUT": output,
				"REPLY": tt.reply, "CURL_EXIT": tt.curlExit, "REQUEST": request,
			})
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d with %q:\n%s", r.code, tt.code, tt.want, r.out)
			}
			if got := readIfExists(t, output); got != tt.output {
				t.Errorf("GITHUB_OUTPUT %q, want %q", got, tt.output)
			}
			if strings.Contains(tt.output, "calibrate=true") && strings.Contains(r.out, "::warning") {
				t.Errorf("a fast runner warns:\n%s", r.out)
			}
			if req := readIfExists(t, request); !strings.Contains(req, `"model": "bench-model"`) || !strings.Contains(req, " 159 160") {
				t.Errorf("request %q lacks the bench model or the whole prompt", req)
			}
		})
	}
}
