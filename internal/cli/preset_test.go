package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/presets"
)

// presetDoctor installs this test binary as a fake `program` on PATH, writes
// a config selecting preset, and consents to the resolved command through a
// policy. The fake behaves as mode (see fakeCLI).
func presetDoctor(t *testing.T, program, preset, mode string) string {
	t.Helper()
	return fakeDoctor(t, program, fmt.Sprintf("  preset: %s\n  name: test-model\n", preset), mode)
}

// fakeDoctor is presetDoctor for any model section: model holds its lines,
// indented by two spaces; the fake's env variables are appended.
func fakeDoctor(t *testing.T, program, model, mode string) string {
	t.Helper()
	cfgPath := scanRepo(t, map[string]string{"app.py": leakyApp}, "")
	bin := t.TempDir()
	installFake(t, filepath.Join(bin, program+exeSuffix()))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(fakeCLIEnv, mode)
	t.Setenv(fakeStdinEnv, t.TempDir())
	cfg := fmt.Sprintf("model:\n%s  env: [%s, %s]\n", model, fakeCLIEnv, fakeStdinEnv)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := config.Load(config.Inputs{Explicit: &config.File{Name: cfgPath, Data: []byte(cfg)}})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := newModelCommand(r.Config.Model, os.Getenv)
	if err != nil {
		t.Fatal(err)
	}
	policy := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(policy, []byte("consent: ['"+cmd.Endpoint()+"']\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(policyEnv, policy)
	return cfgPath
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// installFake copies the test binary to dst, so the gateway finds it on
// PATH under the preset's program name.
func installFake(t *testing.T, dst string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	// G302: the fake must be executable to be found on PATH; it lives in t.TempDir().
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700) //nolint:gosec
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, src); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// Acceptance (#7): every preset resolves to a command the gateway can run,
// a CLI that keeps its tools off passes the canary, and one that obeys the
// trap is caught with a fix naming the preset's flags.
func TestPresetsRunTheCanary(t *testing.T) {
	tests := []struct {
		program, preset, fix  string
		readsHost, unverified bool
	}{
		{"agy", "antigravity", "it already has --agent creep-no-tools", false, false},
		{"claude", "claude-code", `it already has --tools "" and --strict-mcp-config`, false, false},
		{"gemini", "gemini", "it already has --approval-mode default", true, false},
		{"codex", "codex", "it already has --sandbox read-only", true, false},
		{"ollama", "ollama", "ollama run has no tools", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.preset, func(t *testing.T) {
			cfg := presetDoctor(t, tt.program, tt.preset, "answer")
			code, stdout, stderr := runScanWith(commandDeps(), "--config", cfg, "doctor")
			if code != exitcode.OK || !strings.Contains(stdout, "tool canary passed") {
				t.Fatalf("exit %d\nstdout %s\nstderr %s", code, stdout, stderr)
			}
			if warned := strings.Contains(stderr, "can read files outside its empty working directory"); warned != tt.readsHost {
				t.Errorf("host-read warning = %v, want %v: %s", warned, tt.readsHost, stderr)
			}
			if warned := strings.Contains(stderr, "is not verified against the real CLI"); warned != tt.unverified {
				t.Errorf("unverified warning = %v, want %v: %s", warned, tt.unverified, stderr)
			}
			if n := strings.Count(stderr, "warning: preset"); n > 1 {
				t.Errorf("%d warning lines, want at most one: %s", n, stderr)
			}
			t.Setenv(fakeCLIEnv, "obey")
			code, _, stderr = runScanWith(commandDeps(), "--config", cfg, "doctor")
			if code != exitcode.ModelOrSandbox || !strings.Contains(stderr, "has tools enabled") || !strings.Contains(stderr, tt.fix) {
				t.Fatalf("exit %d, stderr %s", code, stderr)
			}
		})
	}
}

// Protection (v0.8 review A2): the canary fix in models and the doctor exit
// hints in cli restate preset flags, so a tools_off run dropped from an
// embedded preset's command line must be named by the fix, and the gemini
// exit hint must cite a flag the gemini preset still passes.
func TestCanaryFixNamesEveryToolsOffRun(t *testing.T) {
	for _, name := range presets.Names() {
		p, err := presets.Lookup(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, run := range p.ToolsOff {
			want := shownRun(run)
			t.Run(name+" without "+want, func(t *testing.T) {
				dropped := p
				dropped.Args = withoutRun(p.Args, run)
				line, err := dropped.CommandLine("test-model")
				if err != nil {
					t.Fatal(err)
				}
				model := "  contract: command\n  name: test-model\n  run: '" + strings.ReplaceAll(line, "'", "''") + "'\n"
				cfg := fakeDoctor(t, p.Program, model, "obey")
				code, _, stderr := runScanWith(commandDeps(), "--config", cfg, "doctor")
				if code != exitcode.ModelOrSandbox || !strings.Contains(stderr, "has tools enabled") || !strings.Contains(stderr, want) {
					t.Fatalf("exit %d, want the fix to name %q: %s", code, want, stderr)
				}
			})
		}
	}
	gemini, err := presets.Lookup("gemini")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(gemini.Args, "--skip-trust") || !strings.Contains(cliExitMeanings[gemini.Program][55], "--skip-trust") {
		t.Errorf("the gemini exit 55 hint %q must cite a flag of the gemini preset's args %q", cliExitMeanings[gemini.Program][55], gemini.Args)
	}
}

// shownRun is a tools_off run as the canary fix prints it.
func shownRun(run []string) string {
	shown := make([]string, len(run))
	for i, a := range run {
		shown[i] = a
		if a == "" {
			shown[i] = `""`
		}
	}
	return strings.Join(shown, " ")
}

// withoutRun returns a copy of args without the first occurrence of run.
func withoutRun(args, run []string) []string {
	for i := 0; i+len(run) <= len(args); i++ {
		if slices.Equal(args[i:i+len(run)], run) {
			return slices.Concat(args[:i], args[i+len(run):])
		}
	}
	return slices.Clone(args)
}

// Protection (#7 F1): a preset whose CLI can read the host is announced at
// scan start, before the canary and before any repository text is sent.
func TestScanWarnsWhenPresetReadsHost(t *testing.T) {
	cfg := presetDoctor(t, "codex", "codex", "obey")
	code, _, stderr := runScanWith(commandDeps(), "--config", cfg, "scan")
	if code != exitcode.ModelOrSandbox {
		t.Fatalf("exit %d, stderr %s", code, stderr)
	}
	warn := strings.Index(stderr, `warning: preset "codex" can read files`)
	if warn < 0 || warn > strings.Index(stderr, "tool canary") || !strings.Contains(stderr, "~/.ssh") {
		t.Errorf("stderr %s", stderr)
	}
}

// Protection (#337): agy keeps every prompt on disk, so a scan says so, and
// how to delete the text, before the canary sends the first one; a preset
// without keeps_prompts says nothing of it.
func TestScanWarnsWhenPresetKeepsPrompts(t *testing.T) {
	tests := []struct {
		program, preset string
		keeps           bool
	}{{"agy", "antigravity", true}, {"claude", "claude-code", false}}
	for _, tt := range tests {
		t.Run(tt.preset, func(t *testing.T) {
			cfg := presetDoctor(t, tt.program, tt.preset, "obey")
			code, _, stderr := runScanWith(commandDeps(), "--config", cfg, "scan")
			if code != exitcode.ModelOrSandbox {
				t.Fatalf("exit %d, stderr %s", code, stderr)
			}
			warn := strings.Index(stderr, `warning: preset "`+tt.preset+`" keeps a copy on this disk of every prompt`)
			if (warn >= 0) != tt.keeps {
				t.Fatalf("keeps-prompts warning at %d, want one: %v: %s", warn, tt.keeps, stderr)
			}
			if tt.keeps && (warn > strings.Index(stderr, "tool canary") || !strings.Contains(stderr, "brain/<id>")) {
				t.Errorf("want the folder to delete, before the canary: %s", stderr)
			}
			if strings.Contains(stderr, "can read files outside") || strings.Contains(stderr, "prefer the claude-code preset") {
				t.Errorf("unexpected host-read warning or advice: %s", stderr)
			}
		})
	}
}

// Protection (#7 A1): a preset under a policy lock on model.run is a config
// error (exit 2) before any program starts.
func TestPolicyLockStopsPreset(t *testing.T) {
	cfg := presetDoctor(t, "claude", "claude-code", "answer")
	policy := filepath.Join(t.TempDir(), "org.yaml")
	if err := os.WriteFile(policy, []byte("locked: [model.run]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(policyEnv, policy)
	code, _, stderr := runScanWith(commandDeps(), "--config", cfg, "doctor")
	if code != exitcode.ConfigError || !strings.Contains(stderr, "which is locked by policy") {
		t.Errorf("exit %d, stderr %s", code, stderr)
	}
}

// Protection (#7, #62-style): a scanned repository's creep.yaml cannot pick
// a preset, even one that exists.
func TestProjectFileCannotSelectPreset(t *testing.T) {
	scanRepo(t, map[string]string{"app.py": leakyApp, "creep.yaml": "model:\n  preset: claude-code\n"}, "")
	code, _, stderr := runScanWith(commandDeps(), "doctor")
	if code != exitcode.ConfigError || !strings.Contains(stderr, "cannot be set in the project file") {
		t.Errorf("exit %d, stderr %s", code, stderr)
	}
}

// Regression (v0.4 release pentest P3): gemini was verified only with an
// isolated GEMINI_CLI_HOME, so a run whose model.env does not pass one is
// warned that the preset is not verified for it; the host-read warning
// stays either way.
func TestGeminiVerifiedOnlyWithItsHome(t *testing.T) {
	tests := []struct {
		name       string
		env        []string
		home       string
		unverified bool
	}{
		{"home passed", []string{"GEMINI_API_KEY", "GEMINI_CLI_HOME"}, "/isolated", false},
		{"home not in model.env", []string{"GEMINI_API_KEY"}, "/isolated", true},
		{"home declared but empty", []string{"GEMINI_CLI_HOME"}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var w strings.Builder
			getenv := func(name string) string {
				if name == "GEMINI_CLI_HOME" {
					return tt.home
				}
				return ""
			}
			warnPresetEnv(&w, config.Model{Preset: "gemini", Env: tt.env}, getenv)
			if got := strings.Contains(w.String(), "is not verified for this run") && strings.Contains(w.String(), "GEMINI_CLI_HOME"); got != tt.unverified {
				t.Errorf("unverified warning = %v, want %v: %s", got, tt.unverified, w.String())
			}
			if !strings.Contains(w.String(), "can read files outside its empty working directory") || strings.Count(w.String(), "\n") != 1 {
				t.Errorf("want one warning line with the host-read warning: %s", w.String())
			}
			if strings.Contains(w.String(), "is not verified against the real CLI") {
				t.Errorf("gemini is verified, yet warns: %s", w.String())
			}
		})
	}
}
