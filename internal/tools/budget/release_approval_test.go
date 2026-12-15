package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// approvalNeeds is what every job of the release environment needs, and
// nothing else, so they all wait for the reviewer at the same moment and one
// approval starts them (#685, ADR 0044).
const approvalNeeds = "    needs: [ancestry, bench-gate]\n"

var (
	jobKey = regexp.MustCompile(`(?m)^  ([a-z][a-z0-9-]*):$`)
	// envKey is a job's environment, as a name or as a mapping whose name
	// follows on the next lines.
	envKey  = regexp.MustCompile(`(?m)^ +environment:[ \t]*(.*)$`)
	envName = regexp.MustCompile(`^\n +name:[ \t]*(.*)`)
	// credential is anything a job outside the environment must not hold:
	// a secret, an environment variable, a write permission or an OIDC token.
	credential = regexp.MustCompile(`secrets\.|vars\.|: write\b|id-token`)
	// jobDisplayName is a job-level name:, which wait-job.sh would match
	// instead of the job key (#690 pentest P1).
	jobDisplayName = regexp.MustCompile(`(?m)^    name:`)
	// statusFunction runs a step after a failed one, so after a failed
	// wait-job.sh (#690 audit A2).
	statusFunction = regexp.MustCompile(`\b(always|failure|cancelled)\s*\(\s*\)`) //nolint:misspell // GitHub's status function is spelled cancelled()
)

// environmentNames returns the environment each environment: key of a
// workflow names, comments and quotes dropped; a mapping without a name
// yields "".
func environmentNames(workflow string) []string {
	var names []string
	for _, m := range envKey.FindAllStringSubmatchIndex(workflow, -1) {
		value := workflow[m[2]:m[3]]
		if strings.TrimSpace(value) == "" {
			value = ""
			if n := envName.FindStringSubmatch(workflow[m[1]:]); n != nil {
				value = n[1]
			}
		}
		value, _, _ = strings.Cut(value, "#")
		names = append(names, strings.Trim(strings.TrimSpace(value), `'"`))
	}
	return names
}

// releaseApprovalProblem says why a tag push of release.yml would ask for
// more than one approval, or reach a credential before it, or "" when it
// does neither.
func releaseApprovalProblem(release string) string {
	if !strings.Contains(release, "\npermissions: {}\n") {
		return "release.yml must set permissions: {} so a job holds only what it names"
	}
	_, jobs, ok := strings.Cut(release, "\njobs:\n")
	if !ok {
		return "release.yml has no jobs"
	}
	if jobDisplayName.MatchString(jobs) {
		return "release.yml: a job sets name:, so wait-job.sh could wait on a job other than its key"
	}
	if strings.Contains(jobs, "continue-on-error") {
		return "release.yml: continue-on-error would let a job pass a failed wait or preflight"
	}
	if statusFunction.MatchString(jobs) {
		return "release.yml: a status function such as always() or failure() would run a step after a failed wait or preflight"
	}
	var gated []string
	for _, m := range jobKey.FindAllStringSubmatch(jobs, -1) {
		name := m[1]
		job := jobBody(release, name)
		envs := environmentNames(job)
		if len(envs) == 0 {
			if credential.MatchString(job) {
				return "release.yml: the " + name + " job holds a secret, a variable, a write permission or an OIDC token outside the release environment, so before the approval"
			}
			continue
		}
		switch {
		case len(envs) > 1 || envs[0] != "release" || !strings.Contains(job, "\n    environment: release\n"):
			return "release.yml: the " + name + " job must name only the release environment, as a plain name; a second environment would hand out credentials without the approval"
		case !strings.Contains(job, approvalNeeds) || strings.Count(job, "needs:") != 1:
			return "release.yml: the " + name + " job must need exactly [ancestry, bench-gate] like every release environment job, or it asks for a second approval"
		case !strings.Contains(job, "    if: github.event_name == 'push'"):
			return "release.yml: the " + name + " job must run only on a tag push"
		}
		gated = append(gated, name)
	}
	if want := []string{"package-token", "release", "package-repos"}; !slices.Equal(gated, want) {
		return "release.yml: the release environment jobs must be exactly package-token, release and package-repos, got " + strings.Join(gated, ", ")
	}
	return ""
}

// Protection (#685, ADR 0044): a tag push asks for exactly one approval of
// the release environment. Every job in it needs exactly [ancestry,
// bench-gate], so they all wait at the same moment, and runs only on a tag
// push; no job outside it holds a secret, a variable, a write permission or
// an OIDC token, so nothing signs, publishes or reads the App key before the
// approval; a second environment, which needs no approval of its own, holds
// nothing; and no other workflow uses the release environment.
func TestReleaseOneApproval(t *testing.T) {
	release, _ := releaseFiles(t)
	if problem := releaseApprovalProblem(release); problem != "" {
		t.Fatal(problem)
	}
	tests := []struct{ name, old, repl, want string }{
		{"push job approved after the verify", packageNeeds, "\n  package-repos:\n    needs: package-verify\n", "second approval"},
		{"release approved after the preflight", "\n  release:\n" + approvalNeeds, "\n  release:\n    needs: [ancestry, bench-gate, package-token]\n", "second approval"},
		{"preflight approved before bench-gate", preflightNeeds, "\n  package-token:\n    needs: ancestry\n", "second approval"},
		{"gated job with two needs lines", preflightNeeds, preflightNeeds + "    needs: release\n", "second approval"},
		{"new gated job after the release", "\n  package-verify:\n", "\n  extra:\n    needs: release\n    if: github.event_name == 'push'\n    runs-on: ubuntu-latest\n    environment: release\n    steps:\n      - run: true\n\n  package-verify:\n", "second approval"},
		{"new gated job approved with the others", "\n  package-verify:\n", "\n  extra:\n" + approvalNeeds + "    if: github.event_name == 'push'\n    runs-on: ubuntu-latest\n    environment: release\n    steps:\n      - run: true\n\n  package-verify:\n", "exactly package-token, release and package-repos"},
		{"key in a second environment", packageNeeds + packageIf + "    runs-on: ubuntu-latest\n    environment: release\n", packageNeeds + packageIf + "    runs-on: ubuntu-latest\n    environment: release-package\n", "only the release environment"},
		{"environment as a mapping", packageNeeds + packageIf + "    runs-on: ubuntu-latest\n    environment: release\n", packageNeeds + packageIf + "    runs-on: ubuntu-latest\n    environment:\n      name: release\n", "plain name"},
		{"environment from an expression", packageNeeds + packageIf + "    runs-on: ubuntu-latest\n    environment: release\n", packageNeeds + packageIf + "    runs-on: ubuntu-latest\n    environment: ${{ github.ref_name }}\n", "only the release environment"},
		{"signing outside the environment", approvalNeeds + "    if: github.event_name == 'push'\n    runs-on: ubuntu-latest\n    environment: release\n    permissions:\n      contents: write", approvalNeeds + "    if: github.event_name == 'push'\n    runs-on: ubuntu-latest\n    permissions:\n      contents: write", "outside the release environment"},
		{"verify job signs", "      contents: read # the published checksums.txt\n", "      contents: read # the published checksums.txt\n      id-token: write\n", "outside the release environment"},
		{"bench gate reads a secret", "          GH_TOKEN: ${{ github.token }}\n        run: bash .github/scripts/bench-latest.sh", "          GH_TOKEN: ${{ secrets.BENCH_TOKEN }}\n        run: bash .github/scripts/bench-latest.sh", "outside the release environment"},
		{"ancestry reads a variable", "      - name: Tagged commit is on main\n", "      - name: Tagged commit is on main\n        env:\n          ID: ${{ vars.PACKAGE_APP_ID }}\n", "outside the release environment"},
		{"dry run writes", "  dry-run:\n    if: github.event_name != 'push'\n    runs-on: ubuntu-latest\n    permissions:\n      contents: read\n", "  dry-run:\n    if: github.event_name != 'push'\n    runs-on: ubuntu-latest\n    permissions:\n      contents: write\n", "outside the release environment"},
		{"gated job on any event", preflightNeeds + "    if: github.event_name == 'push'\n", preflightNeeds + "    if: true\n", "only on a tag push"},
		{"workflow default permissions", "\npermissions: {}\n", "\n", "permissions: {}"},
		{"job display name takes a waited name", "\n  package-verify:\n    needs: release\n", "\n  package-verify:\n    name: verify\n    needs: release\n", "sets name:"},
		{"build after a failed preflight", "      - name: Wait for the package-token preflight\n", "      - name: Wait for the package-token preflight\n        if: always()\n", "status function"},
		{"failed wait ignored", "        run: bash .github/scripts/wait-job.sh package-verify 10800\n", "        run: bash .github/scripts/wait-job.sh package-verify 10800\n        continue-on-error: true\n", "continue-on-error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(release, tt.old) {
				t.Fatalf("release.yml lacks %q", tt.old)
			}
			mutated := strings.Replace(release, tt.old, tt.repl, 1)
			if problem := releaseApprovalProblem(mutated); !strings.Contains(problem, tt.want) {
				t.Fatalf("problem %q, want one naming %q", problem, tt.want)
			}
		})
	}
}

// Protection (#685): only release.yml may use the release environment, by
// any spelling, so no other workflow on a v* tag reaches its credentials.
func TestOnlyReleaseWorkflowUsesReleaseEnvironment(t *testing.T) {
	workflows, err := filepath.Glob(filepath.Join(repoRoot, ".github", "workflows", "*.y*ml"))
	if err != nil || len(workflows) == 0 {
		t.Fatalf("no workflows found: %v", err)
	}
	for _, path := range workflows {
		if filepath.Base(path) == "release.yml" {
			continue
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: the repository's own workflows
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range environmentNames(strings.ReplaceAll(string(data), "\r\n", "\n")) {
			if name == "release" || strings.Contains(name, "${{") {
				t.Errorf("%s uses environment %q; only release.yml may use the release environment", filepath.Base(path), name)
			}
		}
	}
	tests := []struct {
		name, workflow string
		want           []string
	}{
		{"plain", "    environment: release\n", []string{"release"}},
		{"quoted with a comment", "    environment: 'release' # approval\n", []string{"release"}},
		{"double quoted", "    environment: \"release\"\n", []string{"release"}},
		{"mapping", "    environment:\n      name: release\n      url: x\n", []string{"release"}},
		{"mapping without a name", "    environment:\n      url: x\n", []string{""}},
		{"expression", "    environment: ${{ inputs.env }}\n", []string{"${{ inputs.env }}"}},
		{"two jobs", "    environment: bench-cloud\n  b:\n    environment: release\n", []string{"bench-cloud", "release"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := environmentNames("jobs:\n  a:\n" + tt.workflow); !slices.Equal(got, tt.want) {
				t.Fatalf("environmentNames = %q, want %q", got, tt.want)
			}
		})
	}
}
