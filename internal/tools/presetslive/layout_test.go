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
	layoutRun = `go run ./internal/tools/commandusage -home "$GEMINI_CLI_HOME" -cli %s -out "$RUNNER_TEMP/gemini-usage.csv"`
	// doctorRunDir is how the layout step tells a doctor run from a skip:
	// only a run makes this directory (presets-live.sh doctor).
	doctorRunDir = `mktemp -d "$RUNNER_TEMP/presets-live.XXXXXX"`
	layoutSkip   = `if ! compgen -G "$RUNNER_TEMP/presets-live.*" >/dev/null; then`
)

// layoutBody is the whole step after its name line, so no key
// (continue-on-error, if, env, shell) and no command (set +e, || true) can
// be added to soften it; %s is the installed version.
const layoutBody = `        run: |
          ` + layoutSkip + `
            echo "::notice title=presets-live::creep doctor did not run; Gemini session layout check skipped"
            exit 0
          fi
          ` + layoutRun + `
          echo "Gemini session layout: $(grep -vc -e '^#' -e '^model,' "$RUNNER_TEMP/gemini-usage.csv") billed sessions read"
`

// Fitness (#681): the Gemini CLI's session layout is no contract, so the
// gemini job reads the sessions its doctor run left with tools/commandusage,
// between the doctor run and the tools-on control, at the installed
// version, failing on its error and skipping only when the doctor run
// itself was skipped. Each broken copy below must fail the guard.
func TestGeminiSessionLayoutChecked(t *testing.T) {
	wf, script := readFile(t, workflowPath), readFile(t, scriptPath)
	version := headerVersions(t)["gemini"]
	if problems := layoutProblems(wf, script, version); len(problems) > 0 {
		t.Fatalf("presets-live:\n%s", strings.Join(problems, "\n"))
	}
	run := fmt.Sprintf(layoutRun, version)
	tests := []struct{ name, old, new, script, want string }{
		{"no layout step", layoutStep, "      - name: Something else\n", "", "no step"},
		{"other version", run, fmt.Sprintf(layoutRun, "0.69.0"), "", "must be"},
		{"other home", `-home "$GEMINI_CLI_HOME"`, `-home "$RUNNER_TEMP"`, "", "must be"},
		{"layout error ignored", run, run + " || true", "", "must be"},
		{"continue on error", layoutStep, layoutStep + "        continue-on-error: true\n", "", "must be"},
		{"never runs", layoutStep, layoutStep + "        if: false\n", "", "must be"},
		{"errors off", "        run: |\n          " + layoutSkip, "        run: |\n          set +e\n          " + layoutSkip, "", "must be"},
		{"other shell", layoutStep, layoutStep + "        shell: sh {0}\n", "", "must be"},
		{"always skipped", layoutSkip, "if true; then", "", "must be"},
		{"before the doctor run", "      - name: Isolated Gemini home\n", layoutStep + "        run: echo\n      - name: Isolated Gemini home\n", "", "after the doctor run"},
		{"script renames its run directory", "", "", "presets-live.XXXXXX", "presets-live.XXXXXX"},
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
	layoutAt := strings.Index(body, layoutStep)
	if layoutAt < 0 {
		return []string{"job gemini: no step " + strings.TrimSpace(layoutStep) + " (#681)"}
	}
	var problems []string
	want := fmt.Sprintf(layoutBody, version)
	if got := stepBody(body[layoutAt+len(layoutStep):]); got != want {
		problems = append(problems, fmt.Sprintf("job gemini: the layout step must be exactly\n%s(no key or command that softens it), got\n%s", want, got))
	}
	if !strings.Contains(script, doctorRunDir) {
		problems = append(problems, "presets-live.sh: the doctor run must make "+doctorRunDir+", the layout step's sign that it ran")
	}
	doctorAt := strings.Index(body, "presets-live.sh doctor reported GEMINI_API_KEY\n")
	if doctorAt < 0 || layoutAt < doctorAt {
		problems = append(problems, "job gemini: the layout step must come after the doctor run")
	}
	return problems
}

// stepBody is the lines of a step after its "- name:" line: those indented
// past the step list.
func stepBody(rest string) string {
	var b strings.Builder
	for _, line := range strings.SplitAfter(rest, "\n") {
		if !strings.HasPrefix(line, "        ") {
			break
		}
		b.WriteString(line)
	}
	return b.String()
}
