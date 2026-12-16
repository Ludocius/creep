package ciscripts

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const (
	redactBenchWorkflow = "../../../.github/workflows/redact-bench.yml"
	redactBenchJob      = "redact-bench"
	// redactBenchCron is weekly.yml's monthly schedule, the only one on
	// which the redact-bench job runs (#673).
	redactBenchCron = "17 4 1 * *"
	redactBenchIf   = "github.event.schedule == '" + redactBenchCron + "'"
	redactBenchUses = "./.github/workflows/redact-bench.yml"
	// redactBenchRun is the benchmark step's run: every shape once, under
	// a go test timeout, with nothing that lets a failure pass.
	redactBenchRun = `go test -run '^$' -bench '^BenchmarkFileEveryKeyword$' -benchtime=1x -timeout 120m ./internal/redact`
)

// redactBenchEnv is the benchmark step's exact env: the per-shape ceiling
// that R12a tells users to plan for.
var redactBenchEnv = map[string]string{"CREEP_REDACT_CEILING": "10m"}

// weeklyRedactBenchProblems lists every way weekly.yml strays from a
// monthly redact-bench run whose failure reaches the report job: the
// monthly cron, a job that calls the local redact-bench.yml on that cron
// only, read-only and with nothing that lets a failure pass. The report
// job needing it is checked by weeklyReportProblems.
func weeklyRedactBenchProblems(data []byte) []string {
	var w struct {
		On struct {
			Schedule []struct {
				Cron string `yaml:"cron"`
			} `yaml:"schedule"`
		} `yaml:"on"`
		Jobs map[string]struct {
			If              any               `yaml:"if"`
			Uses            string            `yaml:"uses"`
			ContinueOnError any               `yaml:"continue-on-error"`
			Permissions     map[string]string `yaml:"permissions"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &w); err != nil {
		return []string{fmt.Sprintf("weekly.yml: %v", err)}
	}
	var problems []string
	var crons []string
	for _, s := range w.On.Schedule {
		crons = append(crons, s.Cron)
	}
	if !slices.Contains(crons, redactBenchCron) {
		problems = append(problems, fmt.Sprintf("weekly.yml schedules %q, want the monthly %q too", crons, redactBenchCron))
	}
	job, ok := w.Jobs[redactBenchJob]
	if !ok {
		return append(problems, "weekly.yml has no redact-bench job")
	}
	if job.Uses != redactBenchUses {
		problems = append(problems, fmt.Sprintf("redact-bench job uses %q, want %q", job.Uses, redactBenchUses))
	}
	if job.If != redactBenchIf || job.ContinueOnError != nil {
		problems = append(problems, fmt.Sprintf("redact-bench job if %v, want exactly %q and no continue-on-error", job.If, redactBenchIf))
	}
	if len(job.Permissions) != 1 || job.Permissions["contents"] != "read" {
		problems = append(problems, fmt.Sprintf("redact-bench job permissions %v, want exactly contents: read", job.Permissions))
	}
	return problems
}

// redactBenchProblems lists every way redact-bench.yml strays from a
// callable, read-only benchmark that fails over the ceiling: weekly.yml
// can call it, no top-level permission, and one plain run of the
// benchmark with exactly the ceiling env, no if or continue-on-error.
func redactBenchProblems(data []byte) []string {
	var w struct {
		On          map[string]any `yaml:"on"`
		Permissions any            `yaml:"permissions"`
		Jobs        map[string]struct {
			ContinueOnError any               `yaml:"continue-on-error"`
			Permissions     map[string]string `yaml:"permissions"`
			Steps           []ciStep          `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &w); err != nil {
		return []string{fmt.Sprintf("redact-bench.yml: %v", err)}
	}
	var problems []string
	if _, ok := w.On["workflow_call"]; !ok {
		problems = append(problems, "redact-bench.yml has no workflow_call trigger, so weekly.yml cannot call it")
	}
	if p, ok := w.Permissions.(map[string]any); !ok || len(p) != 0 {
		problems = append(problems, fmt.Sprintf("redact-bench.yml top-level permissions %v, want {}", w.Permissions))
	}
	benches := 0
	for name, job := range w.Jobs {
		if len(job.Permissions) != 1 || job.Permissions["contents"] != "read" {
			problems = append(problems, fmt.Sprintf("redact-bench job %s permissions %v, want exactly contents: read", name, job.Permissions))
		}
		if job.ContinueOnError != nil {
			problems = append(problems, fmt.Sprintf("redact-bench job %s sets continue-on-error", name))
		}
		for _, s := range job.Steps {
			if !strings.Contains(s.Run, "BenchmarkFileEveryKeyword") {
				continue
			}
			benches++
			problems = append(problems, redactBenchStepProblems(s)...)
		}
	}
	if benches != 1 {
		problems = append(problems, fmt.Sprintf("redact-bench.yml runs BenchmarkFileEveryKeyword in %d steps, want exactly 1", benches))
	}
	return problems
}

func redactBenchStepProblems(s ciStep) []string {
	var problems []string
	if s.If != nil || s.ContinueOnError != nil {
		problems = append(problems, "benchmark step sets if or continue-on-error")
	}
	if strings.TrimSpace(s.Run) != redactBenchRun {
		problems = append(problems, fmt.Sprintf("benchmark step runs %q, want exactly %q", s.Run, redactBenchRun))
	}
	if len(s.Env) != len(redactBenchEnv) || s.Env["CREEP_REDACT_CEILING"] != redactBenchEnv["CREEP_REDACT_CEILING"] {
		problems = append(problems, fmt.Sprintf("benchmark step env %v, want exactly %v", s.Env, redactBenchEnv))
	}
	return problems
}

// The redact worst case runs monthly from weekly.yml (#673), so a shape
// over the ceiling R12a documents reaches the maintainer through the report
// job: the live workflows pass; each broken copy fails.
func TestWeeklyRunsRedactBenchMonthly(t *testing.T) {
	data, err := os.ReadFile(weeklyWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	live := string(data)
	if problems := weeklyRedactBenchProblems(data); len(problems) > 0 {
		t.Fatalf("weekly.yml:\n%s", strings.Join(problems, "\n"))
	}
	const (
		cron = "    - cron: \"17 4 1 * *\"\n"
		cond = "    if: " + redactBenchIf + "\n"
		// zizmor's self-repository audit wants $/, which actionlint
		// v1.7.12 refuses; the line keeps ./ with a reasoned ignore.
		uses = "    uses: " + redactBenchUses + " # zizmor: ignore[self-repository] actionlint v1.7.12 refuses $/, as for ./ in ci.yml\n"
		perm = "  redact-bench:\n    if: " + redactBenchIf + "\n    permissions:\n      contents: read\n"
	)
	cases := []struct{ name, old, new, want string }{
		{"no monthly cron", cron, "", "want the monthly"},
		{"weekly instead", cron, "    - cron: \"17 4 * * 3\"\n", "want the monthly"},
		{"never runs", cond, "    if: false\n", "want exactly"},
		{"runs every week", cond, "    if: github.event_name == 'schedule'\n", "want exactly"},
		{"may fail silently", cond, cond + "    continue-on-error: true\n", "no continue-on-error"},
		{"other workflow", uses, "    uses: ./.github/workflows/bench.yml\n", "want \"./.github"},
		{"remote copy", uses, "    uses: someone/creep/.github/workflows/redact-bench.yml@main\n", "want \"./.github"},
		{"write token", perm, strings.Replace(perm, "contents: read", "contents: write", 1), "exactly contents: read"},
		{"no job", "\n  redact-bench:\n", "\n  redact-benchz:\n", "no redact-bench job"},
		{"not YAML", "jobs:\n", "jobs: [\n", "weekly.yml:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(live, tc.old) {
				t.Fatalf("the live workflow no longer holds %q; update this case", tc.old)
			}
			problems := weeklyRedactBenchProblems([]byte(strings.Replace(live, tc.old, tc.new, 1)))
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Fatalf("problems = %q, want one containing %q", problems, tc.want)
			}
		})
	}
}

// redact-bench.yml can be called, holds only contents: read and fails a
// shape over the ceiling (#673): the live workflow passes; each broken
// copy fails.
func TestRedactBenchHasCeiling(t *testing.T) {
	data, err := os.ReadFile(redactBenchWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	live := string(data)
	if problems := redactBenchProblems(data); len(problems) > 0 {
		t.Fatalf("redact-bench.yml:\n%s", strings.Join(problems, "\n"))
	}
	const (
		call = "  workflow_call:\n"
		env  = "        env:\n          CREEP_REDACT_CEILING: 10m\n"
		run  = "        run: " + redactBenchRun + "\n"
		perm = "    permissions:\n      contents: read\n"
	)
	cases := []struct{ name, old, new, want string }{
		{"not callable", call, "", "no workflow_call"},
		{"no ceiling", env, "", "want exactly map[CREEP_REDACT_CEILING:10m]"},
		{"looser ceiling", env, strings.Replace(env, "10m", "60m", 1), "want exactly"},
		{"extra env", env, env + "          GOFLAGS: -count=1\n", "want exactly"},
		{"failure swallowed", run, strings.TrimSuffix(run, "\n") + " || true\n", "want exactly"},
		{"step may fail", run, run + "        continue-on-error: true\n", "if or continue-on-error"},
		{"step skipped", run, run + "        if: false\n", "if or continue-on-error"},
		{"benchmark dropped", run, "        run: true\n", "in 0 steps"},
		{"write token", perm, strings.Replace(perm, "contents: read", "contents: write", 1), "exactly contents: read"},
		{"top-level write", "permissions: {}\n", "permissions:\n  contents: write\n", "top-level permissions"},
		{"not YAML", "jobs:\n", "jobs: [\n", "redact-bench.yml:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(live, tc.old) {
				t.Fatalf("the live workflow no longer holds %q; update this case", tc.old)
			}
			problems := redactBenchProblems([]byte(strings.Replace(live, tc.old, tc.new, 1)))
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Fatalf("problems = %q, want one containing %q", problems, tc.want)
			}
		})
	}
}
