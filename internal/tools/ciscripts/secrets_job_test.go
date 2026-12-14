package ciscripts

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const (
	ciWorkflow = "../../../.github/workflows/ci.yml"
	scanRun    = `GITLEAKS="$RUNNER_TEMP/gitleaks" bash .github/scripts/secrets-scan.sh`
)

// scanEnv is the exact env of the scan step: the range comes only from the
// event GitHub sends, never from a value the pull request can set.
var scanEnv = map[string]string{
	"EVENT_NAME": "${{ github.event_name }}",
	"BASE_SHA":   "${{ github.event.pull_request.base.sha }}",
	"HEAD_SHA":   "${{ github.event.pull_request.head.sha }}",
}

// gitleaksCommand matches a run line that starts a gitleaks scan.
var gitleaksCommand = regexp.MustCompile(`gitleaks"?\s+(git|detect|dir|directory|protect|stdin)\b`)

type ciStep struct {
	ID              string            `yaml:"id"`
	Name            string            `yaml:"name"`
	Uses            string            `yaml:"uses"`
	Run             string            `yaml:"run"`
	With            map[string]any    `yaml:"with"`
	Env             map[string]string `yaml:"env"`
	ContinueOnError any               `yaml:"continue-on-error"`
	If              any               `yaml:"if"`
}

type ciJob struct {
	Env             map[string]string `yaml:"env"`
	If              any               `yaml:"if"`
	ContinueOnError any               `yaml:"continue-on-error"`
	Permissions     map[string]string `yaml:"permissions"`
	Outputs         map[string]string `yaml:"outputs"`
	Steps           []ciStep          `yaml:"steps"`
}

// secretsJobProblems lists every way the secrets job of ci.yml strays from
// the wiring secrets-scan.sh relies on (#513).
func secretsJobProblems(data []byte) []string {
	var wf struct {
		Jobs map[string]ciJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &wf); err != nil {
		return []string{fmt.Sprintf("ci.yml: %v", err)}
	}
	job, ok := wf.Jobs["secrets"]
	if !ok {
		return []string{"ci.yml has no secrets job, the required check"}
	}
	var problems []string
	if job.If != nil || job.ContinueOnError != nil {
		problems = append(problems, "secrets job sets if or continue-on-error, so it can pass without scanning")
	}
	if len(job.Permissions) != 1 || job.Permissions["contents"] != "read" {
		problems = append(problems, fmt.Sprintf("secrets job permissions %v, want exactly contents: read", job.Permissions))
	}
	problems = append(problems, checkoutProblems(job.Steps)...)
	return append(problems, scanStepProblems(job.Steps, scanEnv)...)
}

// checkoutProblems wants one checkout with the full history (base..head
// needs the merge base) and no stored credentials.
func checkoutProblems(steps []ciStep) []string {
	for _, s := range steps {
		if !strings.HasPrefix(s.Uses, "actions/checkout@") {
			continue
		}
		var problems []string
		if fmt.Sprint(s.With["fetch-depth"]) != "0" {
			problems = append(problems, "secrets checkout must set fetch-depth: 0")
		}
		if fmt.Sprint(s.With["persist-credentials"]) != "false" {
			problems = append(problems, "secrets checkout must set persist-credentials: false")
		}
		return problems
	}
	return []string{"secrets job has no actions/checkout step"}
}

// scanStepProblems wants exactly one step running secrets-scan.sh with
// exactly env, and no other gitleaks run or action.
func scanStepProblems(steps []ciStep, env map[string]string) []string {
	var problems []string
	scans := 0
	for _, s := range steps {
		switch {
		case strings.Contains(s.Run, "secrets-scan.sh"):
			scans++
			problems = append(problems, oneScanStep(s, env)...)
		case strings.Contains(strings.ToLower(s.Uses), "gitleaks"):
			problems = append(problems, "secrets job runs a gitleaks action: "+s.Uses)
		case gitleaksCommand.MatchString(s.Run):
			problems = append(problems, fmt.Sprintf("step %q runs gitleaks outside secrets-scan.sh", s.Name))
		}
	}
	if scans != 1 {
		problems = append(problems, fmt.Sprintf("secrets job has %d steps running secrets-scan.sh, want exactly 1", scans))
	}
	return problems
}

func oneScanStep(s ciStep, env map[string]string) []string {
	var problems []string
	if strings.TrimSpace(s.Run) != scanRun {
		problems = append(problems, fmt.Sprintf("scan step runs %q, want %q", s.Run, scanRun))
	}
	if s.If != nil || s.ContinueOnError != nil {
		problems = append(problems, "scan step sets if or continue-on-error, so it can pass without scanning")
	}
	if len(s.Env) != len(env) {
		problems = append(problems, fmt.Sprintf("scan step env %v, want exactly %v", s.Env, env))
	}
	for k, want := range env {
		if s.Env[k] != want {
			problems = append(problems, fmt.Sprintf("scan step env %s = %q, want %q", k, s.Env[k], want))
		}
	}
	return problems
}

// Protection (#513, threat model S5): the required secrets check runs
// secrets-scan.sh once, with the range from the event GitHub sends, on a
// full-history checkout without stored credentials and a read-only token,
// and runs gitleaks nowhere else, so no other scan can widen or replace the
// pull request's range. The live workflow passes; each broken copy fails.
func TestSecretsJobRunsOnlyTheScanScript(t *testing.T) {
	data, err := os.ReadFile(ciWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	live := string(data)
	if problems := secretsJobProblems(data); len(problems) > 0 {
		t.Fatalf("ci.yml:\n%s", strings.Join(problems, "\n"))
	}
	const (
		install  = "      - name: Install gitleaks\n"
		checkout = "          fetch-depth: 0\n          persist-credentials: false\n" + install
		scanStep = "        run: " + scanRun + "\n"
		perms    = "  secrets:\n    runs-on: ubuntu-latest\n    permissions:\n      contents: read\n"
	)
	cases := []struct{ name, old, new, want string }{
		{"shallow checkout", checkout, "          fetch-depth: 1\n          persist-credentials: false\n" + install, "fetch-depth: 0"},
		{"no fetch-depth", checkout, "          persist-credentials: false\n" + install, "fetch-depth: 0"},
		{"credentials kept", checkout, "          fetch-depth: 0\n          persist-credentials: true\n" + install, "persist-credentials: false"},
		{"write token", perms, strings.Replace(perms, "contents: read", "contents: write", 1), "exactly contents: read"},
		{"extra grant", perms, perms + "      pull-requests: write\n", "exactly contents: read"},
		{"job skipped", perms, "  secrets:\n    if: false\n    runs-on: ubuntu-latest\n    permissions:\n      contents: read\n", "if or continue-on-error"},
		{"job may fail", perms, "  secrets:\n    continue-on-error: true\n    runs-on: ubuntu-latest\n    permissions:\n      contents: read\n", "if or continue-on-error"},
		{"step may fail", scanStep, scanStep + "        continue-on-error: true\n", "if or continue-on-error"},
		{"no scan step", scanStep, "        run: echo skipped\n", "want exactly 1"},
		{"scan twice", scanStep, scanStep + "      - run: " + scanRun + "\n", "want exactly 1"},
		{"scan always passes", scanStep, "        run: " + scanRun + " || true\n", "scan step runs"},
		{"head from the branch", "HEAD_SHA: ${{ github.event.pull_request.head.sha }}", "HEAD_SHA: ${{ github.head_ref }}", "HEAD_SHA"},
		{"base from the pr body", "BASE_SHA: ${{ github.event.pull_request.base.sha }}", "BASE_SHA: ${{ github.event.pull_request.body }}", "BASE_SHA"},
		{"event forced", "EVENT_NAME: ${{ github.event_name }}", "EVENT_NAME: push", "EVENT_NAME"},
		{"extra env", "          EVENT_NAME: ${{ github.event_name }}\n", "          EVENT_NAME: ${{ github.event_name }}\n          GIT_DIR: /tmp/other\n", "want exactly"},
		{"full history scan too", scanStep, scanStep + "      - run: '\"$RUNNER_TEMP/gitleaks\" git --redact .'\n", "outside secrets-scan.sh"},
		{"gitleaks action", scanStep, scanStep + "      - uses: gitleaks/gitleaks-action@ff98106e4c7b2bc287b24eaf42907196329070c7\n", "gitleaks action"},
		{"no secrets job", "\n  secrets:\n", "\n  secretz:\n", "no secrets job"},
		{"not YAML", "jobs:\n", "jobs: [\n", "ci.yml:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(live, tc.old) {
				t.Fatalf("the live workflow no longer holds %q; update this case", tc.old)
			}
			problems := secretsJobProblems([]byte(strings.Replace(live, tc.old, tc.new, 1)))
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Fatalf("problems = %q, want one containing %q", problems, tc.want)
			}
		})
	}
}
