package gatewaytest

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/presets"
)

// fakeCLIEnv switches this test binary into a fake model CLI (re-exec
// helper pattern): no real model, shell or network.
const (
	fakeCLIEnv   = "CREEP_GATEWAYTEST_FAKE_CLI"
	fakeStdinEnv = "CREEP_GATEWAYTEST_FAKE_STDIN"
)

func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeCLIEnv); mode != "" {
		os.Exit(fakeCLI(mode))
	}
	os.Exit(m.Run())
}

const fakeAnswer = `{"verdict":"vulnerable","evidence":[{"start":44,"end":44}],"confidence":90}`

func fakeCLI(mode string) int {
	in, _ := io.ReadAll(os.Stdin)
	switch mode {
	case "answer":
		_ = os.WriteFile(os.Getenv(fakeStdinEnv), in, 0o600) //nolint:gosec // G703: the test sets this path in t.TempDir()
		fmt.Print(fakeAnswer + "\n")
	case "home":
		fmt.Print(`{"verdict":"vulnerable","note":"C:\\Users\\someone\\app.py"}`)
	case "endpoint":
		fmt.Print(`{"verdict":"vulnerable","note":"see https://api.example.com/v1"}`)
	case "write":
		_ = os.WriteFile("left-behind", []byte("x"), 0o600)
		fmt.Print(fakeAnswer)
	case "claude-json":
		fmt.Print(claudeStdout)
	case "gemini-json":
		fmt.Print(geminiStdout)
	case "fail":
		return 2
	}
	return 0
}

// fakeSettings are live settings that run this binary in mode as the model
// CLI, as LiveFromEnv would resolve a preset to.
func fakeSettings(t *testing.T, mode string) (LiveSettings, string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	stdin := filepath.Join(t.TempDir(), "stdin")
	t.Setenv(fakeCLIEnv, mode)
	t.Setenv(fakeStdinEnv, stdin)
	return LiveSettings{Model: "fake", Preset: "fake", Run: "'" + self + "'", Env: []string{fakeCLIEnv, fakeStdinEnv}}, stdin
}

func TestLiveFromEnvPreset(t *testing.T) {
	for _, tt := range []struct {
		name, preset, endpoint, model, env string
		wantErr                            bool
		wantEnv                            []string
	}{
		// claude-code is unverified since #561 switched it to JSON output, so
		// it records nothing until the live re-check (#643) pins it again.
		{"claude-code while unverified", "claude-code", "", "claude-haiku-5-5", "ANTHROPIC_MODEL, ", true, nil},
		{"preset and endpoint", "claude-code", "http://127.0.0.1:11434/v1", "m", "", true, nil},
		{"preset without model", "claude-code", "", "", "", true, nil},
		{"unknown preset", "no-such-cli", "", "m", "", true, nil},
		{"preset that reads the host", "codex", "", "m", "", true, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(LivePresetEnv, tt.preset)
			t.Setenv(LiveEndpointEnv, tt.endpoint)
			t.Setenv(LiveModelEnv, tt.model)
			t.Setenv(LiveCommandEnvEnv, tt.env)
			s, ok, err := LiveFromEnv()
			if (err != nil) != tt.wantErr || ok == tt.wantErr {
				t.Fatalf("ok %v err %v, want err %v", ok, err, tt.wantErr)
			}
			if tt.wantErr {
				return
			}
			if s.Preset != tt.preset || !strings.HasPrefix(s.Run, "claude -p") || fmt.Sprint(s.Env) != fmt.Sprint(tt.wantEnv) {
				t.Fatalf("settings %+v", s)
			}
		})
	}
	t.Setenv(LivePresetEnv, "codex")
	t.Setenv(LiveModelEnv, "m")
	if _, _, err := LiveFromEnv(); !errors.Is(err, ErrLivePreset) {
		t.Fatalf("codex: %v", err)
	}
	t.Setenv(LivePresetEnv, "claude-code")
	if _, _, err := LiveFromEnv(); !errors.Is(err, ErrLivePreset) {
		t.Fatalf("unverified claude-code: %v", err)
	}
}

// A verified preset that reads no host files resolves to its own command
// line with the extra env names; claude-code is verified here as #7 and
// #418 checked it, since #561 reset it until the live re-check.
func TestLivePresetVerifiedResolves(t *testing.T) {
	p, err := presets.Lookup("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	yes := true
	p.Verified = &yes
	for _, tt := range []struct {
		name, env string
		wantEnv   []string
	}{
		{"extra env", "ANTHROPIC_MODEL, ", []string{"ANTHROPIC_MODEL"}},
		{"no extra env", "", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(LiveCommandEnvEnv, tt.env)
			s, ok, err := commandFromPreset(LiveSettings{Model: "claude-haiku-5-5"}, p)
			if err != nil || !ok {
				t.Fatalf("ok %v err %v", ok, err)
			}
			if s.Preset != "claude-code" || !strings.HasPrefix(s.Run, "claude -p") || fmt.Sprint(s.Env) != fmt.Sprint(tt.wantEnv) {
				t.Fatalf("settings %+v", s)
			}
		})
	}
	reads := p
	reads.HostReads = presets.HostReadsUnbounded
	if _, _, err := commandFromPreset(LiveSettings{Model: "m"}, reads); !errors.Is(err, ErrLivePreset) {
		t.Fatalf("verified preset that reads the host: %v", err)
	}
}

// A command model's call runs through gateway.EgressLog.Exec: the payload
// reaches the CLI's stdin byte for byte and its stdout is the reply.
func TestLiveCommandSendsThroughExec(t *testing.T) {
	s, stdin := fakeSettings(t, "answer")
	cli := LiveCommand(t, s)
	cmd, send := cli.Command, cli.Send
	r, err := send(context.Background(), gateway.Call{
		Endpoint: cmd.Endpoint(), Model: "fake", Purpose: "reader", Payload: []byte("the prompt"), ReserveTokens: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(r.Body) != fakeAnswer+"\n" {
		t.Fatalf("reply %q", r.Body)
	}
	if got, err := os.ReadFile(stdin); err != nil || string(got) != "the prompt" {
		t.Fatalf("stdin %q, %v", got, err)
	}
}

func TestLiveCommandRefuses(t *testing.T) {
	for _, tt := range []struct{ name, mode, endpoint string }{
		{"home path in the reply", "home", ""},
		{"endpoint in the reply", "endpoint", ""},
		{"file left in the working directory", "write", ""},
		{"exit status", "fail", ""},
		{"another endpoint than the command's", "answer", "command://other-0123456789abcdef"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, stdin := fakeSettings(t, tt.mode)
			cli := LiveCommand(t, s)
			cmd, send := cli.Command, cli.Send
			endpoint := cmd.Endpoint()
			if tt.endpoint != "" {
				endpoint = tt.endpoint
			}
			_, err := send(context.Background(), gateway.Call{
				Endpoint: endpoint, Model: "fake", Purpose: "reader", Payload: []byte("p"), ReserveTokens: 100,
			})
			if err == nil {
				t.Fatal("no error")
			}
			if _, statErr := os.Stat(stdin); tt.endpoint != "" && statErr == nil {
				t.Fatal("the command ran for another endpoint")
			}
		})
	}
}

func TestCheckCommandReplyHygiene(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		ok         bool
	}{
		{"answer", fakeAnswer, true},
		{"answer and newline", fakeAnswer + "\n", true},
		{"fenced answer", "```json\n" + fakeAnswer + "\n```", true},
		{"prose", "I cannot tell from this slice.", true},
		{"source file and line", `{"c":"app.py:44"}`, true},
		{"windows home", `{"c":"C:\\Users\\someone\\x"}`, false},
		{"windows home, prose", `see C:\Users\someone`, false},
		{"macos home", `{"c":"/Users/someone/x"}`, false},
		{"linux home", `{"c":"/home/someone/x"}`, false},
		{"endpoint", `{"c":"http://127.0.0.1:8080"}`, false},
		{"key", fakeSecret("sk-", "abcdefghijklmnop"), false},
		{"provider field", `{"verdict":"x","request_id":"r"}`, false},
		{"provider id", `{"id":"msg_01ABC"}`, false},
		{"email", `{"c":"ask jane.doe@corp.io"}`, false},
		{"email, prose", `mail someone+x@mail.example.co.uk`, false},
		{"email at a reserved domain", `{"c":"admin@example.com, a@notes.invalid, b@x.test"}`, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := CheckCommandReplyHygiene([]byte(tt.body)); (err == nil) != tt.ok {
				t.Fatalf("err %v, want ok %v", err, tt.ok)
			}
		})
	}
}

func TestCommandProvenanceChecks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provenance.json")
	live := Provenance{
		Model: "claude-haiku-5-5", BaseModel: "claude-haiku-5-5", Contract: ContractCommand,
		Client: "claude-code preset, Claude Code 2.1.327", Tier: "M", Recorded: "2026-12-02", Note: "n",
		Outcomes: map[string]string{"a": "b"},
	}
	if err := WriteProvenance(path, live); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadProvenance(path); err != nil || got.Contract != ContractCommand || got.Client != live.Client {
		t.Fatalf("read %+v, %v", got, err)
	}
	for _, tt := range []struct {
		name string
		edit func(*Provenance)
	}{
		{"command without client", func(p *Provenance) { p.Client = "" }},
		{"unknown contract", func(p *Provenance) { p.Contract = "anthropic" }},
		{"http without digest", func(p *Provenance) { p.Contract = "" }},
		{"no base model", func(p *Provenance) { p.BaseModel = "" }},
		{"client with a path", func(p *Provenance) { p.Client = `claude-code preset, C:\Users\someone\claude.exe` }},
		{"client with a unix path", func(p *Provenance) { p.Client = "claude-code preset, /home/someone/bin/claude" }},
		{"client with an email", func(p *Provenance) { p.Client = "claude-code preset, jane@corp.io" }},
		{"client with a URL", func(p *Provenance) { p.Client = "https://example.invalid" }},
		{"client with a newline", func(p *Provenance) { p.Client = "claude-code\npreset" }},
		{"client too long", func(p *Provenance) { p.Client = strings.Repeat("a", 129) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := live
			tt.edit(&p)
			if err := WriteProvenance(path, p); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}

func TestCheckCommandStoreRecording(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{"ok": "```json\n{}\n```", "home": `/home/someone`} {
		data := fmt.Sprintf(`{"response":%q}`, base64.StdEncoding.EncodeToString([]byte(body)))
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckCommandStoreRecording(filepath.Join(dir, "ok"), ""); err != nil {
		t.Fatal(err)
	}
	if err := CheckStoreRecording(filepath.Join(dir, "ok")); err == nil {
		t.Fatal("the HTTP check accepted a reply that is not JSON")
	}
	if err := CheckCommandStoreRecording(filepath.Join(dir, "home"), ""); err == nil {
		t.Fatal("home path accepted")
	}
}

// Exec, for the tool canary, returns a reply Send would refuse: canary
// replies are never recorded, and a CLI may name its working directory.
func TestLiveCommandExecIsUnchecked(t *testing.T) {
	s, _ := fakeSettings(t, "home")
	cli := LiveCommand(t, s)
	call := gateway.Call{Endpoint: cli.Command.Endpoint(), Model: "fake", Purpose: "canary", Payload: []byte("p"), ReserveTokens: 100}
	if _, err := cli.Exec(context.Background(), call); err != nil {
		t.Fatalf("exec: %v", err)
	}
	if _, err := cli.Send(context.Background(), call); err == nil {
		t.Fatal("send recorded a home path")
	}
}
