package ciscripts

import (
	"fmt"
	"maps"
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const (
	perlScannerJob = "perl-scanner"
	// perlScannerRun is the job's one run step: the differential test
	// alone, seeded from the run id through the shell, never ${{ }}.
	perlScannerRun = `CREEP_PERL_DIFF_SEED="$GITHUB_RUN_ID" go test -count=1 -run '^TestPerlScannerAgreesWithPerl$' ./internal/discover`
	// perlScannerRunner ships perl 5.38, which the test requires.
	perlScannerRunner = "ubuntu-24.04"
)

// perlScannerEnv is the run step's exact env: the switch that turns the
// skip into a run that fails without perl 5.38.
var perlScannerEnv = map[string]string{"CREEP_PERL_DIFF": "1"}

// perlScannerProblems lists every way weekly.yml's perl-scanner job (#614)
// strays from a read-only run of the differential test that cannot pass
// without perl: exactly contents: read, the pinned runner, no if or
// continue-on-error, a checkout without stored credentials, setup-go, and
// one plain run of the test with CREEP_PERL_DIFF=1.
func perlScannerProblems(data []byte) []string {
	var w struct {
		Jobs map[string]struct {
			RunsOn          any               `yaml:"runs-on"`
			If              any               `yaml:"if"`
			ContinueOnError any               `yaml:"continue-on-error"`
			Permissions     map[string]string `yaml:"permissions"`
			Steps           []ciStep          `yaml:"steps"`
		} `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &w); err != nil {
		return []string{fmt.Sprintf("weekly.yml: %v", err)}
	}
	job, ok := w.Jobs[perlScannerJob]
	if !ok {
		return []string{"weekly.yml has no perl-scanner job"}
	}
	var problems []string
	if job.RunsOn != perlScannerRunner {
		problems = append(problems, fmt.Sprintf("perl-scanner runs on %v, want %s (perl 5.38)", job.RunsOn, perlScannerRunner))
	}
	if job.If != nil || job.ContinueOnError != nil {
		problems = append(problems, "perl-scanner job sets if or continue-on-error, so it can pass without checking")
	}
	if len(job.Permissions) != 1 || job.Permissions["contents"] != "read" {
		problems = append(problems, fmt.Sprintf("perl-scanner job permissions %v, want exactly contents: read", job.Permissions))
	}
	var runs []string
	for _, s := range job.Steps {
		problems = append(problems, perlScannerStepProblems(s, &runs)...)
	}
	if len(runs) != 1 || runs[0] != perlScannerRun {
		problems = append(problems, fmt.Sprintf("perl-scanner job runs %q, want exactly [%q]", runs, perlScannerRun))
	}
	return problems
}

func perlScannerStepProblems(s ciStep, runs *[]string) []string {
	var problems []string
	if s.If != nil || s.ContinueOnError != nil {
		problems = append(problems, "perl-scanner step sets if or continue-on-error")
	}
	switch {
	case strings.HasPrefix(s.Uses, "actions/checkout@"):
		if fmt.Sprint(s.With["persist-credentials"]) != "false" {
			problems = append(problems, "perl-scanner checkout must set persist-credentials: false")
		}
	case strings.HasPrefix(s.Uses, "actions/setup-go@"):
	case s.Uses != "":
		problems = append(problems, "perl-scanner job uses "+s.Uses+", want only checkout and setup-go")
	default:
		*runs = append(*runs, strings.TrimSpace(s.Run))
		if !maps.Equal(s.Env, perlScannerEnv) {
			problems = append(problems, fmt.Sprintf("perl-scanner step env %v, want exactly %v", s.Env, perlScannerEnv))
		}
	}
	return problems
}

// Protection (#614): the weekly perl-scanner job holds only contents: read,
// runs on the runner that ships perl 5.38, checks out without credentials,
// uses no action but checkout and setup-go, and runs the differential test
// once with CREEP_PERL_DIFF=1, so a missing perl fails it rather than
// skipping, and nothing lets a failure pass. The live workflow passes; each
// broken copy fails.
func TestWeeklyPerlScannerJob(t *testing.T) {
	data, err := os.ReadFile(weeklyWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	live := string(data)
	if problems := perlScannerProblems(data); len(problems) > 0 {
		t.Fatalf("weekly.yml:\n%s", strings.Join(problems, "\n"))
	}
	const (
		head  = "  perl-scanner:\n    runs-on: ubuntu-24.04\n    timeout-minutes: 15\n    permissions:\n      contents: read\n"
		step  = "      - name: Perl scanner against perl 5.38\n"
		setup = "      - uses: actions/setup-go@d8cbb8045d7f43706b9177cceb36c1f91a6644d5 # v7.1.0\n        with:\n          go-version-file: go.mod\n          cache: false\n"
		creds = "          persist-credentials: false\n" + setup + step
		env   = "        env:\n          CREEP_PERL_DIFF: \"1\"\n"
		run   = "        run: " + perlScannerRun + "\n"
	)
	cases := []struct{ name, old, new, want string }{
		{"other runner", head, strings.Replace(head, "ubuntu-24.04", "ubuntu-latest", 1), "want ubuntu-24.04"},
		{"write token", head, strings.Replace(head, "contents: read", "contents: write", 1), "exactly contents: read"},
		{"extra scope", head, head + "      issues: read\n", "exactly contents: read"},
		{"job skipped", head, strings.Replace(head, "    runs-on:", "    if: false\n    runs-on:", 1), "if or continue-on-error"},
		{"job may fail", head, strings.Replace(head, "    runs-on:", "    continue-on-error: true\n    runs-on:", 1), "if or continue-on-error"},
		{"step may fail", run, run + "        continue-on-error: true\n", "step sets if or continue-on-error"},
		{"credentials kept", creds, strings.Replace(creds, "persist-credentials: false", "persist-credentials: true", 1), "persist-credentials: false"},
		{"test skipped", env, "", "want exactly map[CREEP_PERL_DIFF:1]"},
		{"extra env", env, env + "          PERL5OPT: -MFoo\n", "want exactly"},
		{"seed from an expression", run, strings.Replace(run, `"$GITHUB_RUN_ID"`, "${{ github.run_id }}", 1), "want exactly"},
		{"failure swallowed", run, strings.TrimSuffix(run, "\n") + " || true\n", "want exactly"},
		{"other tests", run, strings.Replace(run, "'^TestPerlScannerAgreesWithPerl$' ", "", 1), "want exactly"},
		{"third-party action", setup + step, setup + "      - uses: someone/perl@0000000000000000000000000000000000000000\n" + step, "want only checkout and setup-go"},
		{"no job", "\n  perl-scanner:\n", "\n  perl-scannerz:\n", "no perl-scanner job"},
		{"not YAML", "jobs:\n", "jobs: [\n", "weekly.yml:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(live, tc.old) {
				t.Fatalf("the live workflow no longer holds %q; update this case", tc.old)
			}
			problems := perlScannerProblems([]byte(strings.Replace(live, tc.old, tc.new, 1)))
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Fatalf("problems = %q, want one containing %q", problems, tc.want)
			}
		})
	}
}
