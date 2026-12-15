package presetslive

import (
	"fmt"
	"strings"
	"testing"
)

const (
	layoutStep = "      - name: Gemini session layout\n"
	// layoutRun reads the doctor run's sessions with the version the
	// gemini job installed; %s is that version.
	layoutRun = `go run ./internal/tools/commandusage -home "$GEMINI_CLI_HOME" -cli %s -out "$RUNNER_TEMP/gemini-usage.csv"` + "\n"
	// doctorRunDir is how the layout step tells a doctor run from a skip:
	// only a run makes this directory (presets-live.sh doctor).
	doctorRunDir = `mktemp -d "$RUNNER_TEMP/presets-live.XXXXXX"`
	layoutSkip   = `if ! compgen -G "$RUNNER_TEMP/presets-live.*" >/dev/null; then`
)

// Fitness (#681): the Gemini CLI's session layout is no contract, so the
// gemini job reads the sessions its doctor run left with tools/commandusage,
// between the doctor run and the tools-on control, at the installed
// version, skipping only when the doctor run itself was skipped. Each
// broken copy below must fail the guard.
func TestGeminiSessionLayoutChecked(t *testing.T) {
	wf, script := readFile(t, workflowPath), readFile(t, scriptPath)
	version := headerVersions(t)["gemini"]
	if problems := layoutProblems(wf, script, version); len(problems) > 0 {
		t.Fatalf("presets-live:\n%s", strings.Join(problems, "\n"))
	}
	run := fmt.Sprintf(layoutRun, version)
	tests := []struct{ name, old, new, script, want string }{
		{"no layout step", layoutStep, "      - name: Something else\n", "", "no step"},
		{"other version", run, fmt.Sprintf(layoutRun, "0.69.0"), "", "commandusage"},
		{"other home", `-home "$GEMINI_CLI_HOME"`, `-home "$RUNNER_TEMP"`, "", "commandusage"},
		{"layout error ignored", run, strings.TrimSuffix(run, "\n") + " || true\n", "", "commandusage"},
		{"always skipped", layoutSkip, "if true; then", "", "skip"},
		{"skip test gone", layoutSkip + "\n", "if false; then\n", "", "skip"},
		{"before the doctor run", "      - name: Isolated Gemini home\n", layoutStep + "        run: echo\n      - name: Isolated Gemini home\n", "", "after the doctor run"},
		{"script renames its run directory", "", "", "presets-live.XXXXXX", "skip"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			brokenWF, brokenScript := wf, script
			if tt.old != "" {
				if !strings.Contains(wf, tt.old) {
					t.Fatalf("fixture text not in the workflow: %q", tt.old)
				}
				brokenWF = strings.Replace(wf, tt.old, tt.new, 1)
			}
			if tt.script != "" {
				brokenScript = strings.Replace(script, tt.script, "creep-doctor.XXXXXX", 1)
			}
			problems := strings.Join(layoutProblems(brokenWF, brokenScript, version), "\n")
			if !strings.Contains(problems, tt.want) {
				t.Errorf("problems %q, want one naming %q", problems, tt.want)
			}
		})
	}
}

// layoutProblems lists every way the gemini job fails to check the session
// layout: version is the Gemini CLI version the job installs.
func layoutProblems(wf, script, version string) []string {
	body := splitJobs(wf)["gemini"]
	_, step, ok := strings.Cut(body, layoutStep)
	if !ok {
		return []string{"job gemini: no step " + strings.TrimSpace(layoutStep) + " (#681)"}
	}
	step, _, _ = strings.Cut(step, "\n      - ")
	var problems []string
	if !strings.Contains(step, "          "+fmt.Sprintf(layoutRun, version)) {
		problems = append(problems, fmt.Sprintf("job gemini: the layout step must run %q, failing on its error", fmt.Sprintf(layoutRun, version)))
	}
	if !strings.Contains(step, "          "+layoutSkip+"\n") || !strings.Contains(script, doctorRunDir) {
		problems = append(problems, "job gemini: the layout step may skip only when the doctor run made no "+doctorRunDir+" directory")
	}
	doctorAt := strings.Index(body, "presets-live.sh doctor reported GEMINI_API_KEY\n")
	if layoutAt := strings.Index(body, layoutStep); doctorAt < 0 || layoutAt < doctorAt {
		problems = append(problems, "job gemini: the layout step must come after the doctor run")
	}
	return problems
}
