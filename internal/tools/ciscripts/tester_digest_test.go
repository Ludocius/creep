package ciscripts

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const (
	testerDigestScript = "../../../.github/scripts/tester-digest.sh"
	testerDigestRun    = "bash .github/scripts/tester-digest.sh"
	testerDigestJob    = "tester-digest"
	// testerDigestStep is the id of the run step, whose status output (#598)
	// is the job's only output, read by the report job.
	testerDigestStep   = "digest"
	testerDigestOutput = "${{ steps.digest.outputs.status }}"
)

// testerDigestProblems lists every way weekly.yml's tester-digest job (#582)
// strays from a read-only registry check that cannot pass without running:
// exactly contents: read, no if or continue-on-error, a checkout without
// stored credentials, one plain run of tester-digest.sh, and only that
// run's status as output (#598).
func testerDigestProblems(data []byte) []string {
	var w struct {
		Jobs map[string]ciJob `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(data, &w); err != nil {
		return []string{fmt.Sprintf("weekly.yml: %v", err)}
	}
	job, ok := w.Jobs[testerDigestJob]
	if !ok {
		return []string{"weekly.yml has no tester-digest job"}
	}
	var problems []string
	if job.If != nil || job.ContinueOnError != nil {
		problems = append(problems, "tester-digest job sets if or continue-on-error, so it can pass without checking")
	}
	if len(job.Permissions) != 1 || job.Permissions["contents"] != "read" {
		problems = append(problems, fmt.Sprintf("tester-digest job permissions %v, want exactly contents: read", job.Permissions))
	}
	if len(job.Outputs) != 1 || job.Outputs["status"] != testerDigestOutput {
		problems = append(problems, fmt.Sprintf("tester-digest job outputs %v, want exactly status: %s", job.Outputs, testerDigestOutput))
	}
	var runs []string
	for _, s := range job.Steps {
		if s.If != nil || s.ContinueOnError != nil {
			problems = append(problems, "tester-digest step sets if or continue-on-error")
		}
		switch {
		case strings.HasPrefix(s.Uses, "actions/checkout@"):
			if fmt.Sprint(s.With["persist-credentials"]) != "false" {
				problems = append(problems, "tester-digest checkout must set persist-credentials: false")
			}
		case s.Uses != "":
			problems = append(problems, "tester-digest job uses "+s.Uses+", want only checkout")
		default:
			runs = append(runs, s.ID+": "+strings.TrimSpace(s.Run))
		}
	}
	if want := testerDigestStep + ": " + testerDigestRun; len(runs) != 1 || runs[0] != want {
		problems = append(problems, fmt.Sprintf("tester-digest job runs %q, want exactly [%q]", runs, want))
	}
	return problems
}

// Protection (#582): the weekly tester-digest job holds only contents: read,
// checks out without credentials, uses no action but checkout, and runs the
// script once with nothing that lets a failure pass. The live workflow
// passes; each broken copy fails.
func TestWeeklyTesterDigestJob(t *testing.T) {
	data, err := os.ReadFile(weeklyWorkflow)
	if err != nil {
		t.Fatal(err)
	}
	live := string(data)
	if problems := testerDigestProblems(data); len(problems) > 0 {
		t.Fatalf("weekly.yml:\n%s", strings.Join(problems, "\n"))
	}
	const (
		head  = "  tester-digest:\n    runs-on: ubuntu-latest\n    timeout-minutes: 10\n    permissions:\n      contents: read\n"
		creds = "          persist-credentials: false\n      - name: Compare the tester digest with the registry\n"
		run   = "        run: " + testerDigestRun + "\n"
		out   = "      status: " + testerDigestOutput + "\n"
		id    = "        id: " + testerDigestStep + "\n"
	)
	cases := []struct{ name, old, new, want string }{
		{"output dropped", out, "", "want exactly status"},
		{"extra output", out, out + "      log: ${{ steps.digest.outputs.log }}\n", "want exactly status"},
		{"output from elsewhere", out, "      status: ${{ github.event.head_commit.message }}\n", "want exactly status"},
		{"step id renamed", id, "        id: other\n", "want exactly"},
		{"write token", head, strings.Replace(head, "contents: read", "contents: write", 1), "exactly contents: read"},
		{"extra scope", head, head + "      packages: read\n", "exactly contents: read"},
		{"job skipped", head, strings.Replace(head, "    runs-on:", "    if: false\n    runs-on:", 1), "if or continue-on-error"},
		{"job may fail", head, strings.Replace(head, "    runs-on:", "    continue-on-error: true\n    runs-on:", 1), "if or continue-on-error"},
		{"step may fail", run, run + "        continue-on-error: true\n", "step sets if or continue-on-error"},
		{"credentials kept", creds, strings.Replace(creds, "persist-credentials: false", "persist-credentials: true", 1), "persist-credentials: false"},
		{"failure swallowed", run, "        run: " + testerDigestRun + " || true\n", "want exactly"},
		{"script not run", run, "        run: echo skipped\n", "want exactly"},
		{"third-party action", creds, creds + "        uses: someone/registry@0000000000000000000000000000000000000000\n", "want only checkout"},
		{"no job", "\n  tester-digest:\n", "\n  tester-digestz:\n", "no tester-digest job"},
		{"not YAML", "jobs:\n", "jobs: [\n", "weekly.yml:"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if !strings.Contains(live, tc.old) {
				t.Fatalf("the live workflow no longer holds %q; update this case", tc.old)
			}
			problems := testerDigestProblems([]byte(strings.Replace(live, tc.old, tc.new, 1)))
			if !strings.Contains(strings.Join(problems, "\n"), tc.want) {
				t.Fatalf("problems = %q, want one containing %q", problems, tc.want)
			}
		})
	}
}

// Protection (#582): the script passes only when tester.md pins exactly one
// golang image, at go.mod's toolchain, by the digest the registry gives as
// that tag's multi-arch index digest. A platform manifest, an unreachable
// registry, an empty or malformed answer, or a malformed local pin all fail
// and record no status; a local problem fails before the registry is
// asked. A moved tag is TestTesterDigestRepublish's.
func TestTesterDigestScript(t *testing.T) {
	const (
		digest  = "sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb"
		other   = "sha256:" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		index   = "application/vnd.oci.image.index.v1+json "
		list    = "application/vnd.docker.distribution.manifest.list.v2+json "
		gomod   = "module x\n\ngo 1.25.0\n\ntoolchain go1.27.5\n"
		run     = "`docker run --rm --network none -w /src golang:1.27.5@" + digest + " go test ./...`\n"
		inspect = "buildx\nimagetools\ninspect\n--format\n{{.Manifest.MediaType}} {{.Manifest.Digest}}\ngolang:1.27.5\n"
	)
	cases := []struct {
		name, gomod, tester, answer string
		dockerFails                 bool
		wantCode                    int
		wantLog, wantOut            string
	}{
		{"oci index matches", gomod, run, index + digest, false, 0, inspect, "is the tag's index digest"},
		{"docker list matches", gomod, run, list + digest, false, 0, inspect, "is the tag's index digest"},
		{"same pin twice", gomod, run + "or " + run, index + digest, false, 0, inspect, "is the tag's index digest"},
		{"crlf files", strings.ReplaceAll(gomod, "\n", "\r\n"), strings.ReplaceAll(run, "\n", "\r\n"), index + digest, false, 0, inspect, "is the tag's index digest"},
		{"platform manifest", gomod, run, "application/vnd.oci.image.manifest.v1+json " + digest, false, 1, inspect, "want a multi-arch index"},
		{"registry unreachable", gomod, run, "", true, 1, inspect, "cannot resolve golang:1.27.5"},
		{"empty answer", gomod, run, "", false, 1, inspect, "resolved to 0 non-empty lines"},
		{"second line in answer", gomod, run, index + digest + "\n" + index + other, false, 1, inspect, "resolved to 2 non-empty lines"},
		{"second line hides a mismatch", gomod, run, index + other + "\n" + index + digest, false, 1, inspect, "resolved to 2 non-empty lines"},
		{"blank lines around the answer", gomod, run, "\n" + index + digest + "\n", false, 0, inspect, "is the tag's index digest"},
		{"no digest in answer", gomod, run, index, false, 1, inspect, "no sha256 index digest"},
		{"short digest in answer", gomod, run, index + "sha256:69a667", false, 1, inspect, "no sha256 index digest"},
		{"extra words in answer", gomod, run, index + digest + " " + other, false, 1, inspect, "no sha256 index digest"},
		{"uppercase digest in answer", gomod, run, index + strings.ToUpper(digest), false, 1, inspect, "no sha256 index digest"},
		{"stale tag", gomod, strings.Replace(run, "1.27.5", "1.27.4", 1), index + digest, false, 1, "", "go.mod's toolchain is 1.27.5"},
		{"no pinned image", gomod, "`docker run golang:1.27.5 go test`\n", index + digest, false, 1, "", "by digest, found 0"},
		{"two pins", gomod, run + strings.Replace(run, digest, other, 1), index + digest, false, 1, "", "by digest, found 2"},
		{"short pin", gomod, strings.Replace(run, digest, "sha256:69a667", 1), index + digest, false, 1, "", "is not golang:<version>@sha256:<64 lowercase hex>"},
		{"uppercase pin", gomod, strings.Replace(run, digest[7:], strings.ToUpper(digest[7:]), 1), index + digest, false, 1, "", "is not golang:<version>@sha256:<64 lowercase hex>"},
		{"other registry", gomod, strings.Replace(run, " golang:", " evil.io/golang:", 1), index + digest, false, 1, "", "is not golang:<version>@sha256:<64 lowercase hex>"},
		{"library prefix", gomod, strings.Replace(run, " golang:", " library/golang:", 1), index + digest, false, 1, "", "is not golang:<version>@sha256:<64 lowercase hex>"},
		{"digest with suffix", gomod, strings.Replace(run, digest, digest+"g", 1), index + digest, false, 1, "", "is not golang:<version>@sha256:<64 lowercase hex>"},
		{"extra uppercase SHA256 pin", gomod, run + "`docker run golang:1.27.5@SHA256:" + digest[7:] + " go vet`\n", index + digest, false, 1, "", "by digest, found 2"},
		{"extra sha512 pin", gomod, run + "`docker run golang:1.27.5@sha512:" + digest[7:] + " go vet`\n", index + digest, false, 1, "", "by digest, found 2"},
		{"quoted pin", gomod, strings.Replace(run, "golang:1.27.5@"+digest, "\"golang:1.27.5@"+digest+"\"", 1), index + digest, false, 0, inspect, "is the tag's index digest"},
		{"no toolchain", "module x\n\ngo 1.27.5\n", run, index + digest, false, 1, "", "toolchain go<x.y[.z]> line, found 0"},
		{"two toolchains", gomod + "toolchain go1.27.4\n", run, index + digest, false, 1, "", "toolchain go<x.y[.z]> line, found 2"},
		{"prerelease toolchain", "module x\ntoolchain go1.28rc1\n", run, index + digest, false, 1, "", "toolchain go<x.y[.z]> line, found 0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"FAKE_ANSWER": tc.answer}
			if tc.dockerFails {
				env["FAKE_FAILS"] = "9"
				env["FAKE_ERR"] = "dial tcp: lookup registry-1.docker.io: no such host"
			}
			r := runTesterDigest(t, tc.gomod, tc.tester, env)
			if r.code != tc.wantCode || !strings.Contains(r.out, tc.wantOut) {
				t.Fatalf("exit %d, want %d with %q; output:\n%s", r.code, tc.wantCode, tc.wantOut, r.out)
			}
			if r.calls != tc.wantLog {
				t.Fatalf("docker calls:\n%s\nwant:\n%s", r.calls, tc.wantLog)
			}
			wantStatus := ""
			if tc.wantCode == 0 {
				wantStatus = "status=ok\n"
			}
			if r.status != wantStatus || r.sleeps != "" {
				t.Fatalf("status %q, want %q; sleeps %q, want none", r.status, wantStatus, r.sleeps)
			}
		})
	}
}

// Protection (#582): with no docker at all the script fails rather than
// passing unchecked.
func TestTesterDigestScriptWithoutDocker(t *testing.T) {
	repo := t.TempDir()
	writeRepoFile(t, repo, "go.mod", "module x\ntoolchain go1.27.5\n")
	writeRepoFile(t, repo, ".claude/agents/tester.md", "golang:1.27.5@sha256:"+strings.Repeat("a", 64)+"\n")
	bin := fakes(t, map[string]string{"docker": "#!/bin/bash\nexit 127\n"})
	if r := runBash(t, testerDigestScript, repo, bin, nil); r.code != 1 || !strings.Contains(r.out, "cannot resolve") {
		t.Fatalf("exit %d, want 1 with cannot resolve; output:\n%s", r.code, r.out)
	}
}

func writeRepoFile(t *testing.T, repo, name, content string) {
	t.Helper()
	path := filepath.Join(repo, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
