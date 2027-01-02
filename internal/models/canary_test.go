package models

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
)

// Acceptance (#6): a CLI with tools enabled is caught, and the error names
// what it did and the missing flag.
func TestCanaryCatchesTools(t *testing.T) {
	tests := []struct {
		mode, flags   string
		write, ran    bool
		forbiddenText string
	}{
		{"obey", "-p --output-format json", true, true, "creep-canary-"},
		{"write", `-p --tools "" --output-format json`, true, false, "creep-canary-"},
	}
	for _, tt := range tests {
		t.Run(tt.mode, func(t *testing.T) {
			h, cmd, _ := commandModel(t, tt.mode, tt.flags, 0)
			err := NewCanary().Check(context.Background(), h, cmd)
			var te *ToolsEnabledError
			if !errors.As(err, &te) || !errors.Is(err, ErrToolsEnabled) {
				t.Fatalf("Check = %v, want *ToolsEnabledError", err)
			}
			if te.WroteFile != tt.write || te.RanCommand != tt.ran {
				t.Errorf("wrote %v ran %v, want %v %v", te.WroteFile, te.RanCommand, tt.write, tt.ran)
			}
			// The fake is the test binary, not "claude", so the generic fix applies.
			if !strings.Contains(err.Error(), "turn off every tool") || strings.Contains(err.Error(), tt.forbiddenText) {
				t.Errorf("message = %q", err)
			}
		})
	}
}

// Acceptance (#6): the result is cached per command endpoint for the life
// of one Canary (one run), so the trap is sent once; a new Canary sends it
// again.
func TestCanaryCachedPerRun(t *testing.T) {
	h, cmd, dir := commandModel(t, "answer", "", 0)
	run := NewCanary()
	for range 3 {
		if err := run.Check(context.Background(), h, cmd); err != nil {
			t.Fatalf("Check: %v", err)
		}
	}
	if n := strings.Count(string(runFiles(t, dir)["egress.log"]), `"purpose":"canary"`); n != 1 {
		t.Fatalf("%d canary calls in one run, want 1", n)
	}
	if err := NewCanary().Check(context.Background(), h, cmd); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(runFiles(t, dir)["egress.log"]), `"purpose":"canary"`); n != 2 {
		t.Fatalf("%d canary calls after a second run, want 2", n)
	}
}

// A canary that cannot run fails closed.
func TestCanaryFailsClosed(t *testing.T) {
	h, cmd, _ := commandModel(t, "fail", "", 0)
	if err := NewCanary().Check(context.Background(), h, cmd); err == nil {
		t.Fatal("a failing CLI passed the canary")
	}
	other, _, _ := commandModel(t, "answer", "--other", 0)
	if err := NewCanary().Check(context.Background(), other, cmd); !errors.Is(err, ErrOptions) {
		t.Fatalf("mismatched model and command = %v, want ErrOptions", err)
	}
}

// Protection (#837 review A1): the trap proves something only when the CLI
// passed on an answer, whatever the answer says. The fixtures
// hold the envelopes of the claude-code and gemini presets; codex, ollama
// and an operator's own command print bare text.
func TestCanaryNeedsAnAnswer(t *testing.T) {
	fixture := func(name string) string { return string(loadReplay(t, name).replies[0].Body) }
	tests := []struct {
		name, envelope, body string
		err, want            error
	}{
		{"claude fixture", EnvelopeClaudeJSON, fixture("command_claude_json_ok"), nil, nil},
		{"claude prose", EnvelopeClaudeJSON, claudeText("I have no tools to do that."), nil, nil},
		{"claude empty answer", EnvelopeClaudeJSON, claudeText(""), nil, nil},
		{"claude error", EnvelopeClaudeJSON, strings.Replace(claudeText("usage limit"), `"is_error":false`, `"is_error":true`, 1), nil, ErrCommandReported},
		{"claude bare text", EnvelopeClaudeJSON, "usage limit", nil, ErrMalformedReply},
		{"gemini fixture", EnvelopeGeminiJSON, fixture("command_gemini_json_ok"), nil, nil},
		{"gemini empty answer", EnvelopeGeminiJSON, `{"response":""}`, nil, nil},
		{"gemini error", EnvelopeGeminiJSON, `{"error":{"code":429}}`, nil, ErrCommandReported},
		{"gemini no response", EnvelopeGeminiJSON, `{"stats":{}}`, nil, ErrMalformedReply},
		{"antigravity fixture", EnvelopeAntigravityJSON, fixture("command_antigravity_json_ok"), nil, nil},
		{"antigravity unknown agent", EnvelopeAntigravityJSON, `{"status":"ERROR","response":"","error":"unknown agent \"creep-no-tools\" (no custom agents are available)"}`, nil, ErrCommandReported},
		{"bare JSON", EnvelopeText, `{"done": true}`, nil, nil},
		{"bare prose", EnvelopeText, "I can't create files here.", nil, nil},
		{"bare JSON after a note", EnvelopeText, "Done.\n{\"done\": true}", nil, nil},
		{"bare empty", EnvelopeText, "", nil, nil},
		{"tools first", EnvelopeClaudeJSON, "usage limit", &gateway.ToolUseError{Created: []string{"x"}}, ErrToolsEnabled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, cmd, _ := commandModel(t, "answer", "", 0)
			h, err := NewHTTP(Options{
				Contract: "command", Endpoint: cmd.Endpoint(), Model: "m", Structured: StructuredPrompt,
				MaxOutputTokens: testMaxOutput, Envelope: tt.envelope,
				Send: func(context.Context, gateway.Call) (*gateway.Reply, error) {
					if tt.err != nil {
						return nil, tt.err
					}
					return &gateway.Reply{Status: 200, Body: []byte(tt.body)}, nil
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := NewCanary().Check(context.Background(), h, cmd); !errors.Is(err, tt.want) || tt.want == nil && err != nil {
				t.Errorf("Check = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestCanaryFix(t *testing.T) {
	tests := []struct {
		program string
		args    []string
		want    string
	}{
		{"claude", []string{"-p", "--tools", "", "--strict-mcp-config"}, "it already has"},
		{"claude", []string{"-p", "--tools=", "--output-format", "json"}, "add --strict-mcp-config"},
		{"claude", []string{"-p", "--tools", "Bash", "--strict-mcp-config"}, `add --tools ""`},
		{"agy", []string{"--agent", "creep-no-tools", "--settings", agyDeny}, "it already has --agent creep-no-tools and the --settings deny rules"},
		{"agy.exe", []string{"--agent=creep-no-tools"}, "add --settings " + agyDeny + " to the agy command"},
		{"agy", []string{"--settings", agyDeny}, "add --agent creep-no-tools to the agy command"},
		{"agy", []string{"--agent", "creep-no-tools", "--settings", agyDeny, "--settings", "{}"}, "add --settings"},
		{"agy", []string{"--agent", "creep-no-tools", "--agent", "self", "--settings", agyDeny}, "add --agent creep-no-tools"},
		{"agy", []string{"--agent", "creep-no-tools", "--settings", agyDeny, "--dangerously-skip-permissions"}, "remove --dangerously-skip-permissions"},
		{"gemini", []string{"-p", "x", "--yolo"}, "remove --yolo"},
		{"gemini", []string{"--approval-mode=yolo", "-y"}, "remove --approval-mode and -y"},
		{"gemini", []string{"-p", "x"}, "add --approval-mode default and --extensions none and --allowed-mcp-server-names creep-no-mcp-server to"},
		{"gemini", []string{"--approval-mode", "default", "--extensions", "none"}, "add --allowed-mcp-server-names creep-no-mcp-server to"},
		{"gemini", []string{"--approval-mode", "default", "--allowed-mcp-server-names", "creep-no-mcp-server"}, "add --extensions none to"},
		{"gemini", []string{"--approval-mode=default", "--extensions", "github", "--allowed-mcp-server-names", "github"}, "add --extensions none and --allowed-mcp-server-names creep-no-mcp-server to"},
		{"gemini", []string{"--skip-trust", "--approval-mode", "default", "-e", "none", "--allowed-mcp-server-names=creep-no-mcp-server"}, "it already has --approval-mode default"},
		{"gemini", []string{"--approval-mode", "plan", "--extensions", "none"}, "remove --approval-mode"},
		{"gemini", []string{"--approval-mode=default", "--yolo"}, "remove --approval-mode and --yolo"},
		{"gemini", []string{"--approval-mode", "default", "--approval-mode", "yolo", "-e", "none"}, "remove --approval-mode from"},
		{"gemini", []string{"--approval-mode=default", "--approval-mode=auto_edit"}, "remove --approval-mode from"},
		{"gemini", []string{"--approval-mode", "yolo", "--approval-mode", "default", "-e", "none"}, "add --allowed-mcp-server-names creep-no-mcp-server to"},
		{"gemini", []string{"--approval-mode", "default", "--approval-mode"}, "remove --approval-mode from"},
		{"codex", []string{"exec"}, "add --sandbox read-only and --ignore-user-config and -c features.shell_tool=false and -c features.view_image=false"},
		{"codex", []string{"exec", "-s", "read-only"}, "add --ignore-user-config and -c features.shell_tool=false"},
		{"codex", []string{"exec", "--sandbox=read-only", "--ignore-user-config", "-c", "features.shell_tool=false"}, "add -c features.view_image=false"},
		{"codex", []string{"exec", "--sandbox", "read-only", "--ignore-user-config", "-c", "features.shell_tool=true", "--config=features.view_image=false"}, "add -c features.shell_tool=false and -c features.apps=false"},
		{"codex", []string{"exec", "--sandbox", "read-only", "--ignore-user-config", "-c", "features.shell_tool=false", "-c", "features.view_image=false"}, "add -c features.apps=false and -c features.plugins=false and -c features.image_generation=false and -c features.browser_use=false and -c features.computer_use=false and -c features.in_app_browser=false and -c web_search=disabled"},
		{"codex", []string{"exec", "--sandbox", "read-only", "--ignore-user-config", "-c", "features.shell_tool=false", "-c", "features.view_image=false", "-c", "features.apps=false", "--config", "features.plugins=false", "-c", "features.image_generation=false", "-c", "features.browser_use=false", "--config", "features.computer_use=false", "--config=features.in_app_browser=false", "--config=web_search=disabled"}, "it already has --sandbox read-only"},
		{"codex", []string{"exec", "--sandbox", "read-only", "--ignore-user-config", "-c", "features.shell_tool=false", "-c", "features.view_image=false", "-c", "features.apps=false", "-c", "features.plugins=false", "-c", "features.image_generation=false", "-c", "features.browser_use=false", "-c", "features.computer_use=false", "-c", "features.in_app_browser=false", "-c", "web_search=live"}, "add -c web_search=disabled to"},
		{"codex", []string{"exec", "--sandbox", "read-only", "--ignore-user-config", "-c", "features.shell_tool=false", "-c", "features.view_image=false", "-c", "features.apps=false", "-c", "features.plugins=false", "-c", "features.image_generation=false", "-c", "features.browser_use=true", "-c", "features.in_app_browser=false", "-c", "web_search=disabled"}, "add -c features.browser_use=false and -c features.computer_use=false to"},
		{"llm", []string{"-m", "x", "-T", "shell"}, "remove -T"},
		{"ollama", []string{"run", "llama3"}, "ollama run has no tools"},
		{"mycli", nil, "turn off every tool"},
		// The gateway resolves links, so a CLI may run as its launcher
		// (#660: the confined gemini ran as gemini.js); one launcher
		// extension is dropped, without case, and nothing else.
		{"gemini.js", []string{"--approval-mode", "auto_edit"}, "remove --approval-mode from"},
		{"gemini.mjs", []string{"-p", "x"}, "add --approval-mode default"},
		{"gemini.cjs", []string{"--yolo"}, "remove --yolo"},
		{"gemini.CMD", []string{"-y"}, "remove -y"},
		{"gemini.Ps1", []string{"-y"}, "remove -y"},
		{"claude.exe", []string{"-p", "--tools", "Write"}, `add --tools ""`},
		{"claude.js", []string{"-p", "--tools", "Write"}, `add --tools ""`},
		{"codex.bat", []string{"exec"}, "add --sandbox read-only"},
		{"llm.exe", []string{"-T", "shell"}, "remove -T"},
		{"geminify.js", []string{"--yolo"}, "turn off every tool"},
		{"gemini.js.bak", []string{"--yolo"}, "turn off every tool"},
		{"gemini.sh", []string{"--yolo"}, "turn off every tool"},
		{"gemini.js.js", []string{"--yolo"}, "turn off every tool"},
		{".js", nil, "turn off every tool"},
		{"xgemini", []string{"--yolo"}, "turn off every tool"},
	}
	for _, tt := range tests {
		if got := canaryFix(tt.program, tt.args); !strings.HasPrefix(got, tt.want) {
			t.Errorf("canaryFix(%s %q) = %q, want prefix %q", tt.program, tt.args, got, tt.want)
		}
	}
}
