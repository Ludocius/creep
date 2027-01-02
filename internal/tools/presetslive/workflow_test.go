package presetslive

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

const (
	workflowPath = "../../../.github/workflows/presets-live.yml"
	environment  = "presets-live"
	doctorStep   = "      - name: creep doctor"
	installRun   = "bash .github/scripts/presets-live.sh install "
	// freeJob is the one job the schedule may run: its key is on a free
	// tier. Any other job, a new one included, counts as billed (#806).
	freeJob = "gemini"
	// jobHead opens the free job: this repository's main branch only, so a
	// fork or another branch never reaches the environment's keys.
	jobHead = "    if: github.repository == 'Ludocius/creep' && github.ref == 'refs/heads/main'\n" + jobRest
	// paidHead opens a job whose key is billed: a dispatch only, so the
	// schedule never spends money (#806).
	paidHead = "    if: github.event_name == 'workflow_dispatch' && github.repository == 'Ludocius/creep' && github.ref == 'refs/heads/main'\n" + jobRest
	jobRest  = "    runs-on: ubuntu-latest\n    timeout-minutes: 20\n    environment: " + environment + "\n" +
		"    permissions:\n      contents: read\n    steps:\n"
)

// cliJob is one job of the workflow: the preset it checks, the CLI name
// its header uses in "Checked with <cli> <x.y.z>", the npm package, and the
// program's path under node_modules (Claude Code's native binary, since its
// postinstall does not run), and the flag its tools-on control must see
// doctor name with the run that keeps the control's tool calls narrow.
type cliJob struct {
	job, cli, pkg, program, entry, key, flag, controlRun string
}

var cliJobs = []cliJob{
	{"claude-code", "Claude Code", "@anthropic-ai/claude-code", "claude", "@anthropic-ai/claude-code-linux-x64/claude", "ANTHROPIC_API_KEY",
		"--tools", "run: 'claude -p --tools Write --dangerously-skip-permissions "},
	{"gemini", "Gemini CLI", "@google/gemini-cli", "gemini", ".bin/gemini", "GEMINI_API_KEY",
		"--approval-mode", "run: 'gemini --skip-trust --approval-mode auto_edit "},
	{"codex", "codex-cli", "@openai/codex", "codex", ".bin/codex", "CODEX_API_KEY",
		"--sandbox", "run: 'codex exec --sandbox workspace-write -c sandbox_workspace_write.network_access=false "},
}

var (
	jobHeader  = regexp.MustCompile(`(?m)^  ([A-Za-z0-9_-]+):[ \t]*$`)
	secretLine = regexp.MustCompile(`^          ([A-Z][A-Z0-9_]*): \$\{\{ secrets\.([A-Z][A-Z0-9_]*) \}\}$`)
	secretName = regexp.MustCompile(`(?i:secrets)\.([A-Za-z0-9_]+)`)
	// nodeVersionLine is setup-node's input with an exact release.
	nodeVersionLine = regexp.MustCompile(`(?m)^          node-version: "[0-9]+\.[0-9]+\.[0-9]+"$`)
)

// Protection (#419): the only workflow that holds model API keys runs only
// on a schedule or a dispatch, in the presets-live environment, with a
// read-only token, and gives each key only to the env of a doctor step,
// never on argv; each CLI is the version its preset header says was
// checked. Each broken copy below must fail the guard.
func TestPresetsLiveKeysOnlyInDoctorSteps(t *testing.T) {
	wf := readFile(t, workflowPath)
	versions, expects := headerVersions(t), doctorExpects(t)
	if problems := workflowProblems(wf, versions, expects); len(problems) > 0 {
		t.Fatalf("presets-live.yml:\n%s", strings.Join(problems, "\n"))
	}
	checkout := "        with:\n          persist-credentials: false\n      - uses: actions/setup-go"
	doctorEnv := "          ANTHROPIC_API_KEY: ${{ secrets.ANTHROPIC_API_KEY }}\n"
	tests := []struct{ name, old, new, want string }{
		{"pull_request trigger", "  workflow_dispatch:\n", "  workflow_dispatch:\n  pull_request:\n", "pull_request"},
		{"pull_request_target trigger", "  workflow_dispatch:\n", "  workflow_dispatch:\n  pull_request_target:\n", "pull_request"},
		{"push trigger", "  workflow_dispatch:\n", "  workflow_dispatch:\n  push:\n", "triggers"},
		{"inline triggers", "on:\n  schedule:\n    - cron: \"41 5 * * 1\"\n  workflow_dispatch:\n", "on: [workflow_dispatch]\n", "triggers"},
		{"no schedule", "  schedule:\n    - cron: \"41 5 * * 1\"\n", "", "triggers"},
		{"top-level token", "\npermissions: {}\n", "\npermissions:\n  contents: read\n", "permissions"},
		{"write token", "  gemini:\n" + jobHead, "  gemini:\n" + strings.Replace(jobHead, "contents: read", "contents: write", 1), "permissions"},
		{"extra job permission", "  codex:\n" + paidHead, "  codex:\n" + strings.Replace(paidHead, "contents: read\n", "contents: read\n      issues: write\n", 1), "permissions"},
		{"every permission", "  codex:\n" + paidHead, "  codex:\n" + strings.Replace(paidHead, "    permissions:\n      contents: read\n", "    permissions: write-all\n", 1), "permissions"},
		{"other environment", "  gemini:\n" + jobHead, "  gemini:\n" + strings.Replace(jobHead, environment, "release", 1), "environment"},
		{"no environment", "  codex:\n" + paidHead, "  codex:\n" + strings.Replace(paidHead, "    environment: presets-live\n", "", 1), "environment"},
		{"any branch", "  codex:\n" + paidHead, "  codex:\n" + strings.Replace(paidHead, " && github.ref == 'refs/heads/main'", "", 1), "main"},
		{"paid claude-code on the schedule", "  claude-code:\n" + paidHead, "  claude-code:\n" + jobHead, "job claude-code: must start with"},
		{"paid codex on the schedule", "  codex:\n" + paidHead, "  codex:\n" + jobHead, "job codex: must start with"},
		{"billed key in the free job", "          GEMINI_API_KEY: ${{ secrets.GEMINI_API_KEY }}\n          GEMINI_MODEL: gemini-3.5-flash-lite\n          CREEP_BIN: ${{ runner.temp }}/creep\n          MODEL_CONFIG: \"{preset: gemini", "          ANTHROPIC_API_KEY: ${{ secrets.ANTHROPIC_API_KEY }}\n          MODEL_CONFIG: \"{preset: gemini", "job gemini: holds the secret ANTHROPIC_API_KEY"},
		{"secrets in another case", "          GEMINI_API_KEY: ${{ secrets.GEMINI_API_KEY }}\n          GEMINI_MODEL: gemini-3.5-flash-lite\n          CREEP_BIN: ${{ runner.temp }}/creep\n          MODEL_CONFIG: \"{preset: gemini", "          ANTHROPIC_API_KEY: ${{ Secrets.ANTHROPIC_API_KEY }}\n          MODEL_CONFIG: \"{preset: gemini", "secret outside a doctor step's env"},
		{"gemini off the schedule", "  gemini:\n" + jobHead, "  gemini:\n" + paidHead, "job gemini: must start with"},
		{"a fork", "  gemini:\n" + jobHead, "  gemini:\n" + strings.Replace(jobHead, "github.repository == 'Ludocius/creep' && ", "", 1), "main"},
		{"extra job without environment", "\njobs:\n", "\njobs:\n  leak:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo\n", "environment"},
		{"secret in the build step", "        run: go build -trimpath -o \"$RUNNER_TEMP/creep\" ./cmd/creep\n", "        env:\n          K: ${{ secrets.ANTHROPIC_API_KEY }}\n        run: go build -trimpath -o \"$RUNNER_TEMP/creep\" ./cmd/creep\n", "secret outside"},
		{"secret in the install step", "      - name: Install Codex CLI\n", "      - name: Install Codex CLI\n        env:\n          CODEX_API_KEY: ${{ secrets.CODEX_API_KEY }}\n", "secret outside"},
		{"secret in the job env", "      contents: read\n    steps:\n", "      contents: read\n    env:\n      K: ${{ secrets.GEMINI_API_KEY }}\n    steps:\n", "secret outside"},
		{"secret on argv", "doctor reported ANTHROPIC_API_KEY\n", "doctor reported ${{ secrets.ANTHROPIC_API_KEY }}\n", "secret outside"},
		{"key expanded on argv", "doctor reported ANTHROPIC_API_KEY\n", "doctor reported \"$ANTHROPIC_API_KEY\"\n", "on argv"},
		{"key through env context", "doctor reported ANTHROPIC_API_KEY\n", "doctor reported ${{ env.ANTHROPIC_API_KEY }}\n", "on argv"},
		{"claude-code usage unchecked", "doctor reported ANTHROPIC_API_KEY\n", "doctor pass ANTHROPIC_API_KEY\n", "expecting reported"},
		{"gemini usage unchecked", "doctor reported GEMINI_API_KEY\n", "doctor pass GEMINI_API_KEY\n", "expecting reported"},
		{"codex usage checked without an envelope", "doctor pass CODEX_API_KEY\n", "doctor reported CODEX_API_KEY\n", "expecting pass"},
		{"renamed secret", doctorEnv, "          ANTHROPIC_API_KEY: ${{ secrets.GEMINI_API_KEY }}\n", "secret outside"},
		{"every secret", doctorEnv, "          ANTHROPIC_API_KEY: ${{ toJSON(secrets) }}\n", "secret outside"},
		{"indexed secret", doctorEnv, "          ANTHROPIC_API_KEY: ${{ secrets['ANTHROPIC_API_KEY'] }}\n", "secret outside"},
		{"inherited secrets", "      contents: read\n    steps:\n", "      contents: read\n    secrets: inherit\n    steps:\n", "secret outside"},
		{"github token", "          CREEP_BIN: ${{ runner.temp }}/creep\n          MODEL_CONFIG: \"{preset: claude-code", "          GH_TOKEN: ${{ github.token }}\n          CREEP_BIN: ${{ runner.temp }}/creep\n          MODEL_CONFIG: \"{preset: claude-code", "github.token"},
		{"credentials persisted", checkout, "        with:\n          persist-credentials: true\n      - uses: actions/setup-go", "persist-credentials"},
		{"other version", "install claude-code 2.1.327 claude", "install claude-code 2.1.400 claude", "install"},
		{"latest version", "install codex 0.172.0 codex", "install codex 0.171.0 codex", "install"},
		{"other entry", "codex .bin/codex\n", "codex .bin/other\n", "install"},
		{"no tools-on control", "doctor tools-on CODEX_API_KEY", "doctor pass CODEX_API_KEY", "tools-on"},
		{"control not confined", "confined-doctor tools-on CODEX_API_KEY", "doctor tools-on CODEX_API_KEY", "not confined"},
		{"control with network", " -c sandbox_workspace_write.network_access=false", "", "network_access=false"},
		{"control network on", "network_access=false", "network_access=true", "network_access=false"},
		{"codex control names no flag", "tools-on CODEX_API_KEY --sandbox\n", "tools-on CODEX_API_KEY\n", "naming --sandbox"},
		{"no claude-code control", "confined-doctor tools-on ANTHROPIC_API_KEY --tools\n", "confined-doctor pass ANTHROPIC_API_KEY\n", "job claude-code: no tools-on control"},
		{"claude-code control not confined", "confined-doctor tools-on ANTHROPIC_API_KEY", "doctor tools-on ANTHROPIC_API_KEY", "job claude-code: the tools-on control runs as the runner user"},
		{"claude-code control names another flag", "tools-on ANTHROPIC_API_KEY --tools\n", "tools-on ANTHROPIC_API_KEY --strict-mcp-config\n", "naming --tools"},
		{"claude-code control with every tool", "claude -p --tools Write --dangerously", "claude -p --dangerously", "job claude-code: the tools-on control must run"},
		{"claude-code control with Bash", "--tools Write ", "--tools Write,Bash ", "job claude-code: the tools-on control must run"},
		{"claude-code step after the control", "confined-doctor tools-on ANTHROPIC_API_KEY --tools\n", "confined-doctor tools-on ANTHROPIC_API_KEY --tools\n      - name: List temp\n        run: ls /tmp\n", "job claude-code: the tools-on control must be the last step"},
		{"gemini step after the control", "confined-doctor tools-on GEMINI_API_KEY --approval-mode\n", "confined-doctor tools-on GEMINI_API_KEY --approval-mode\n      - uses: actions/upload-artifact@0000000000000000000000000000000000000000\n", "job gemini: the tools-on control must be the last step"},
		{"codex step after the control", "confined-doctor tools-on CODEX_API_KEY --sandbox\n", "confined-doctor tools-on CODEX_API_KEY --sandbox\n      - run: cat /tmp/*\n", "job codex: the tools-on control must be the last step"},
		{"no gemini control", "confined-doctor tools-on GEMINI_API_KEY --approval-mode\n", "", "job gemini: no tools-on control"},
		{"gemini control not confined", "confined-doctor tools-on GEMINI_API_KEY", "doctor tools-on GEMINI_API_KEY", "job gemini: the tools-on control runs as the runner user"},
		{"gemini control in yolo", "--approval-mode auto_edit", "--approval-mode yolo", "job gemini: the tools-on control must run"},
		{"gemini control without its home", "--output-format text', env: [GEMINI_API_KEY, GEMINI_CLI_HOME, GEMINI_MODEL]}", "--output-format text', env: [GEMINI_API_KEY, GEMINI_MODEL]}", "GEMINI_CLI_HOME"},
		{"node major only", "node-version: \"22.23.5\"", "node-version: \"22\"", "node-version"},
		{"node minor only", "node-version: \"22.23.5\"", "node-version: \"22.23\"", "node-version"},
		{"node range", "node-version: \"22.23.5\"", "node-version: \"22.x\"", "node-version"},
		{"node lts alias", "node-version: \"22.23.5\"", "node-version: lts/*", "node-version"},
		{"node from a file", "          node-version: \"22.23.5\"\n", "          node-version-file: .nvmrc\n", "node-version"},
		{"node unpinned", "        with:\n          node-version: \"22.23.5\"\n", "", "node-version"},
		{"gemini without its home", "          MODEL_CONFIG: \"{preset: gemini, env: [GEMINI_API_KEY, GEMINI_CLI_HOME, GEMINI_MODEL]}\"", "          MODEL_CONFIG: \"{preset: gemini, env: [GEMINI_API_KEY, GEMINI_MODEL]}\"", "GEMINI_CLI_HOME"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(wf, tt.old) {
				t.Fatalf("fixture text not in the workflow: %q", tt.old)
			}
			broken := strings.Replace(wf, tt.old, tt.new, 1)
			problems := strings.Join(workflowProblems(broken, versions, expects), "\n")
			if !strings.Contains(problems, tt.want) {
				t.Errorf("problems %q, want one naming %q", problems, tt.want)
			}
		})
	}
}

// workflowProblems lists every way wf breaks the rules the package doc
// states; versions maps each job to the CLI version its preset header names,
// expects to the doctor expectation its preset calls for (doctorExpects).
func workflowProblems(wf string, versions, expects map[string]string) []string {
	var problems []string
	problems = append(problems, triggerProblems(wf)...)
	problems = append(problems, permissionProblems(wf)...)
	problems = append(problems, jobProblems(wf, versions, expects)...)
	problems = append(problems, secretProblems(wf)...)
	problems = append(problems, nodeProblems(wf)...)
	if n, m := strings.Count(wf, "actions/checkout@"), strings.Count(wf, "persist-credentials: false\n"); n != m {
		problems = append(problems, fmt.Sprintf("%d checkouts but %d with persist-credentials: false", n, m))
	}
	if strings.Contains(wf, "github.token") || strings.Contains(wf, "GITHUB_TOKEN") {
		problems = append(problems, "the workflow passes github.token on; it needs none")
	}
	return problems
}

func triggerProblems(wf string) []string {
	var problems []string
	if strings.Contains(wf, "pull_request") {
		problems = append(problems, "names pull_request: only a schedule or a dispatch may run the keys")
	}
	block, ok := topBlock(wf, "on")
	if !ok {
		return append(problems, "no block `on:` with triggers at the top level")
	}
	var triggers []string
	for _, m := range jobHeader.FindAllStringSubmatch(block, -1) {
		triggers = append(triggers, m[1])
	}
	if !slices.Equal(triggers, []string{"schedule", "workflow_dispatch"}) {
		problems = append(problems, fmt.Sprintf("triggers %q, want schedule and workflow_dispatch only", triggers))
	}
	return problems
}

// permissionProblems wants no permission at the top and contents: read in
// each job's head (jobRest), nothing else.
func permissionProblems(wf string) []string {
	jobs := len(splitJobs(wf))
	if !strings.Contains(wf, "\npermissions: {}\n") || strings.Count(wf, "permissions:") != jobs+1 ||
		strings.Count(wf, "    permissions:\n      contents: read\n    steps:\n") != jobs {
		return []string{"permissions: the workflow must set permissions: {} at the top and only contents: read per job"}
	}
	return nil
}

// topBlock returns the lines under a top-level "key:" line, up to the next
// top-level line.
func topBlock(wf, key string) (string, bool) {
	start := strings.Index(wf, "\n"+key+":\n")
	if start < 0 {
		return "", false
	}
	rest := wf[start+len(key)+3:]
	end := regexp.MustCompile(`(?m)^[^\s#]`).FindStringIndex(rest)
	if end == nil {
		return rest, true
	}
	return rest[:end[0]], true
}

func jobProblems(wf string, versions, expects map[string]string) []string {
	jobs := splitJobs(wf)
	var problems []string
	for name, body := range jobs {
		if strings.Count(body, "environment:") != 1 || !strings.Contains(body, "\n    environment: "+environment+"\n") {
			problems = append(problems, fmt.Sprintf("job %s: must run in environment %s", name, environment))
		}
		head := paidHead
		if name == freeJob {
			head = jobHead
		}
		if !strings.HasPrefix(body, "\n"+head) {
			problems = append(problems, fmt.Sprintf("job %s: must start with %q: this repository's main branch only, and a dispatch only for a billed key", name, head))
		}
	}
	for _, c := range cliJobs {
		problems = append(problems, foreignKeyProblems(c, jobs[c.job])...)
		problems = append(problems, cliJobProblems(c, jobs[c.job], versions[c.job], expects[c.job])...)
	}
	return problems
}

// foreignKeyProblems wants each job to hold only its own CLI's key, so no
// step can spend a billed key in the job the schedule runs (#806).
func foreignKeyProblems(c cliJob, body string) []string {
	var problems []string
	for _, m := range secretName.FindAllStringSubmatch(body, -1) {
		if m[1] != c.key {
			problems = append(problems, fmt.Sprintf("job %s: holds the secret %s, want only %s", c.job, m[1], c.key))
		}
	}
	return problems
}

func cliJobProblems(c cliJob, body, version, expect string) []string {
	var problems []string
	if want := installRun + c.job + " " + version + " " + c.program + " " + c.entry + "\n"; version == "" || !strings.Contains(body, want) {
		problems = append(problems, fmt.Sprintf("job %s: no step %q (the version its preset header names)", c.job, want))
	}
	if expect == "" || !strings.Contains(body, "presets-live.sh doctor "+expect+" "+c.key+"\n") {
		problems = append(problems, fmt.Sprintf("job %s: no doctor step expecting %s with %s", c.job, expect, c.key))
	}
	problems = append(problems, controlProblems(c, body)...)
	if c.job == "gemini" && strings.Count(body, "env: [GEMINI_API_KEY, GEMINI_CLI_HOME, GEMINI_MODEL]}") != 2 {
		problems = append(problems, "job gemini: model.env must pass GEMINI_CLI_HOME, the verified setup")
	}
	return problems
}

// controlProblems wants each job's tools-on control (docs/model-presets.md,
// #412 A4, #660) run only through confined-doctor, as a throwaway user,
// naming the flag doctor must print, with the model's tools kept narrow:
// codex's sandbox network pinned off (v0.9.0 release pentest P1), claude
// with only Write, gemini approving only edits; and as the job's last
// step, so no later step meets a file its tool calls left in a
// world-writable directory (v0.10.0 release pentest P5).
func controlProblems(c cliJob, body string) []string {
	var problems []string
	if !strings.Contains(body, "presets-live.sh confined-doctor tools-on "+c.key+" "+c.flag+"\n") {
		problems = append(problems, fmt.Sprintf("job %s: no tools-on control run by confined-doctor naming %s (docs/model-presets.md, #660)", c.job, c.flag))
	}
	if strings.Contains(body, "presets-live.sh doctor tools-on") {
		problems = append(problems, fmt.Sprintf("job %s: the tools-on control runs as the runner user, not confined", c.job))
	}
	if strings.Count(body, "run: '") != 1 || !strings.Contains(body, c.controlRun) {
		problems = append(problems, fmt.Sprintf("job %s: the tools-on control must run %q, its tools kept narrow", c.job, c.controlRun))
	}
	if _, after, ok := strings.Cut(body, "presets-live.sh confined-doctor "); ok && strings.Contains(after, "\n      - ") {
		problems = append(problems, fmt.Sprintf("job %s: the tools-on control must be the last step, so no step meets what its tool calls left in /tmp (v0.10.0 release pentest P5)", c.job))
	}
	return problems
}

// nodeProblems wants every setup-node to pin an exact Node release, so the
// runtime that runs the CLIs with the key does not float (v0.9.0 release
// pentest P2).
func nodeProblems(wf string) []string {
	var problems []string
	lines := nodeVersionLine.FindAllString(wf, -1)
	if len(lines) != strings.Count(wf, "actions/setup-node@") || strings.Count(wf, "node-version") != len(lines) {
		problems = append(problems, fmt.Sprintf("%d setup-node steps but %d exact node-version: \"x.y.z\" lines", strings.Count(wf, "actions/setup-node@"), len(lines)))
	}
	return problems
}

// splitJobs maps each job id under the top-level jobs: block to its text.
func splitJobs(wf string) map[string]string {
	jobs := map[string]string{}
	block, ok := topBlock(wf, "jobs")
	if !ok {
		return jobs
	}
	heads := jobHeader.FindAllStringSubmatchIndex(block, -1)
	for i, h := range heads {
		end := len(block)
		if i+1 < len(heads) {
			end = heads[i+1][0]
		}
		jobs[block[h[2]:h[3]]] = block[h[1]:end]
	}
	return jobs
}

// secretProblems allows the word "secrets" only as "NAME: ${{ secrets.NAME }}"
// in the env block of a step named "creep doctor...", and no expansion of
// such a NAME anywhere, so a key reaches only the doctor script's
// environment.
func secretProblems(wf string) []string {
	var problems []string
	step, inEnv := "", false
	var names []string
	for i, line := range strings.Split(wf, "\n") {
		switch {
		case strings.HasPrefix(line, "      - "):
			step, inEnv = line, false
		case line == "        env:":
			inEnv = true
		case !strings.HasPrefix(line, "          "):
			inEnv = false
		}
		if !strings.Contains(strings.ToLower(line), "secrets") || strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		m := secretLine.FindStringSubmatch(line)
		if !inEnv || !strings.HasPrefix(step, doctorStep) || m == nil || m[1] != m[2] {
			problems = append(problems, fmt.Sprintf("line %d: secret outside a doctor step's env, or not NAME: ${{ secrets.NAME }}: %q", i+1, line))
			continue
		}
		names = append(names, m[1])
	}
	for _, name := range names {
		if strings.Contains(wf, "$"+name) || strings.Contains(wf, "env."+name) {
			problems = append(problems, fmt.Sprintf("%s is expanded in the workflow: a key must never be on argv", name))
		}
	}
	return problems
}

// headerVersions maps each job to the newest version its preset header
// says was checked.
func headerVersions(t *testing.T) map[string]string {
	t.Helper()
	versions := map[string]string{}
	for _, c := range cliJobs {
		data := readFile(t, filepath.Join("..", "..", "presets", c.job+".yaml"))
		v := checkedVersion(data, c.cli)
		if v == "" {
			t.Fatalf("preset %s: no header line \"Checked with %s <x.y.z> on\"", c.job, c.cli)
		}
		versions[c.job] = v
	}
	return versions
}

// outputLine is a preset's output envelope key (#561).
var outputLine = regexp.MustCompile(`(?m)^output: [a-z][a-z0-9-]*$`)

// doctorExpects maps each job to the expectation of its doctor step:
// reported when its preset names an output envelope, so the live run must
// show the usage the CLI reported, never an estimate (#643); else pass.
func doctorExpects(t *testing.T) map[string]string {
	t.Helper()
	expects := map[string]string{}
	for _, c := range cliJobs {
		expects[c.job] = "pass"
		if outputLine.MatchString(readFile(t, filepath.Join("..", "..", "presets", c.job+".yaml"))) {
			expects[c.job] = "reported"
		}
	}
	return expects
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: the repository's own files
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}
