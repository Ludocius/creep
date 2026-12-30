package ciscripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	benchCPU = "../../../.github/scripts/bench-cpu.sh"
	// fakeOllamaDocker answers the calls of bench-cpu.sh: LIBS are the
	// container's CPU libraries, which -delete cuts to KEPT, and LOG its log.
	fakeOllamaDocker = `#!/bin/sh
echo "$*" >>"$CALLS"
case "$*" in
  "logs box") printf '%s\n' "$LOG" >&2; exit ;;
  "exec box test -f /usr/lib/ollama/libggml-cpu-haswell.so") case "$LIBS" in *haswell*) exit 0 ;; esac; exit 1 ;;
  "exec box find /usr/lib/ollama -name libggml-cpu-*.so ! -name libggml-cpu-haswell.so -delete") exit "${DELETE_EXIT:-0}" ;;
  "exec box find /usr/lib/ollama -name libggml-cpu-*.so") printf '%s\n' "$KEPT"; exit ;;
esac
echo "unexpected docker $*"; exit 9
`
)

// #803: every nightly has to compute on the same CPU library, or its results
// follow the runner's processor. A container that still holds another one, a
// log that names another one or none, and a model name that hides which one
// it was all fail before the bench uploads anything.
func TestBenchCPU(t *testing.T) {
	const (
		haswell = "/usr/lib/ollama/libggml-cpu-haswell.so"
		icelake = "/usr/lib/ollama/libggml-cpu-icelake.so"
		loaded  = "load_backend: loaded CPU backend from "
		model   = "creep-bench-haswell-qwen2.5-coder-7b-dae161e27b0e"
	)
	tests := []struct {
		name, mode string
		env        map[string]string
		code       int
		want       string
	}{
		{"pins", "pin", map[string]string{"LIBS": haswell + icelake, "KEPT": haswell}, 0, "can load the CPU library haswell only"},
		{"the image lacks it", "pin", map[string]string{"LIBS": icelake}, 1, "no CPU library haswell"},
		{"the removal fails", "pin", map[string]string{"LIBS": haswell, "KEPT": haswell, "DELETE_EXIT": "1"}, 1, ""},
		{"another one stays", "pin", map[string]string{"LIBS": haswell, "KEPT": haswell + "\n" + icelake}, 1, "still has"},
		{"nothing stays", "pin", map[string]string{"LIBS": haswell}, 1, "still has"},
		{"a runner without AVX2", "pin", map[string]string{"LIBS": haswell, "KEPT": haswell, "FLAGS": "avx avx2x"}, 1, "has no AVX2"},
		{"a runner with more", "check", map[string]string{"LOG": loaded + haswell, "FLAGS": "avx2 avx512f amx_int8"}, 0, "(left unused: amx_int8 avx512f)"},
		{"loaded it", "check", map[string]string{"LOG": loaded + haswell}, 0, "CPU library haswell on Test CPU 1 (left unused: no avx512f or amx_int8)"},
		{"loaded it twice", "check", map[string]string{"LOG": loaded + haswell + "\n" + loaded + haswell}, 0, "CPU library haswell on"},
		{"loaded another", "check", map[string]string{"LOG": loaded + icelake}, 1, "loaded 'icelake', want haswell"},
		{"loaded both", "check", map[string]string{"LOG": loaded + haswell + "\n" + loaded + icelake}, 1, "loaded 'haswell icelake'"},
		{"loaded none", "check", map[string]string{"LOG": "starting"}, 1, "loaded 'no CPU library'"},
		{"model name without the library", "check", map[string]string{"LOG": loaded + haswell, "BENCH_MODEL": "creep-bench-qwen2.5-coder-7b-dae161e27b0e"}, 1, "must name the CPU library"},
		{"library name with a pattern", "pin", map[string]string{"BENCH_CPU": "*"}, 1, "not a library name"},
		{"no mode", "", nil, 1, "usage"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			cpuinfo, flags := filepath.Join(dir, "cpuinfo"), tt.env["FLAGS"]
			if flags == "" {
				flags = "avx avx2"
			}
			if err := os.WriteFile(cpuinfo, []byte(strings.Repeat("model name\t: Test CPU 1\nflags\t\t: "+flags+"\n", 2)), 0o600); err != nil {
				t.Fatal(err)
			}
			env := map[string]string{
				"BENCH_CPU": "haswell", "BENCH_MODEL": model, "OLLAMA_CONTAINER": "box",
				"CPUINFO": cpuinfo, "CALLS": filepath.Join(dir, "calls"),
			}
			for k, v := range tt.env {
				env[k] = v
			}
			r := runBash(t, benchCPU, dir, fakes(t, map[string]string{"docker": fakeOllamaDocker}), env, tt.mode)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d with %q:\n%s", r.code, tt.code, tt.want, r.out)
			}
			if strings.Contains(r.out, "unexpected docker") {
				t.Fatalf("a call the fake does not know:\n%s", r.out)
			}
		})
	}
}
