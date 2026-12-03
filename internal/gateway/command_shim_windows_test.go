package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// shimPresetArgs are the embedded presets' args (internal/presets,
// TestPresetArgsPinned pins the same lists); gateway may not import
// presets (docs/architecture.md §3), so they are copied here.
var shimPresetArgs = map[string][]string{
	"claude-code": {"-p", "--tools", "", "--strict-mcp-config", "--output-format", "text"},
	"gemini":      {"--skip-trust", "--approval-mode", "default", "--extensions", "none", "--allowed-mcp-server-names", "creep-no-mcp-server", "--output-format", "text"},
	"codex":       {"exec", "--sandbox", "read-only", "--ignore-user-config", "-c", "features.shell_tool=false", "-c", "features.view_image=false", "-c", "features.apps=false", "-c", "features.plugins=false", "-c", "features.image_generation=false", "-c", "features.browser_use=false", "-c", "features.computer_use=false", "-c", "features.in_app_browser=false", "-c", "web_search=disabled", "-c", "project_root_markers=[]", "--skip-git-repo-check", "--ephemeral", "--color", "never", "-"},
	"ollama":      {"run", "llama3.1:8b", "--format", "json"},
}

// writeShim writes an npm-style .cmd shim outside the repository that
// forwards its arguments with %* to this test binary, as the shims of
// claude, gemini and codex forward them to node.exe.
func writeShim(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(t.TempDir(), "fakecli.cmd")
	body := "@ECHO off\r\n\"" + self + "\" %*\r\n"
	if err := os.WriteFile(shim, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return shim
}

// shimRun is a model.run line for shim with args, each single-quoted so
// splitCommandLine keeps it whole, empty strings included.
func shimRun(shim string, args []string) string {
	parts := []string{"'" + shim + "'"}
	for _, a := range args {
		parts = append(parts, "'"+a+"'")
	}
	return strings.Join(parts, " ")
}

// Acceptance (#418): all three model CLIs install on Windows as npm .cmd
// shims, which run under cmd.exe. Each preset's argv, with its empty
// string, "-" and "project_root_markers=[]", reaches the program behind
// the shim byte for byte.
func TestExecCmdShimKeepsPresetArgs(t *testing.T) {
	shim := writeShim(t)
	for name, args := range shimPresetArgs {
		t.Run(name, func(t *testing.T) {
			opts := fakeOptions(t, "argv", 10*time.Second)
			opts.Run = shimRun(shim, args)
			c, err := NewCommand(opts)
			if err != nil {
				t.Fatalf("NewCommand: %v", err)
			}
			reply, err := openLog(t, runDir(t)).Exec(context.Background(), c, commandCall(c, "x"))
			if err != nil {
				t.Fatalf("Exec: %v", err)
			}
			var got []string
			if err := json.Unmarshal(reply.Body, &got); err != nil {
				t.Fatalf("argv reply %q: %v", reply.Body, err)
			}
			if !slices.Equal(got, args) {
				t.Errorf("argv behind the shim = %q, want %q", got, args)
			}
		})
	}
}

// Security (#418, #226): on timeout the shim's whole tree is killed, so
// the program cmd.exe started cannot outlive the run and keep writing.
func TestExecKillsCmdShimTree(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "late-mark")
	opts := fakeOptions(t, "late", time.Second)
	opts.Run = shimRun(writeShim(t), nil)
	opts.Env = append(opts.Env, fakeMarkEnv)
	getenv := opts.Getenv
	opts.Getenv = func(k string) string {
		if k == fakeMarkEnv {
			return mark
		}
		return getenv(k)
	}
	c, err := NewCommand(opts)
	if err != nil {
		t.Fatal(err)
	}
	_, err = openLog(t, runDir(t)).Exec(context.Background(), c, commandCall(c, "x"))
	if !errors.Is(err, ErrCommandTimeout) {
		t.Fatalf("Exec = %v, want ErrCommandTimeout", err)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Fatalf("the program behind the shim never started: %v", err)
	}
	if helperBeating(t, mark) {
		t.Errorf("the program behind the shim outlived the timeout and still writes %s", mark)
	}
}

// Protection (#418): cmd.exe expands %VAR%, drops ^ and splits on | in a
// shim's arguments even when Go quotes them, so a .cmd or .bat program
// with such an argument is refused before anything runs; an .exe gets the
// same argument unchanged.
func TestNewCommandRefusesBatchSpecialArgs(t *testing.T) {
	shim := writeShim(t)
	bat := strings.TrimSuffix(shim, ".cmd") + ".BAT"
	if err := os.WriteFile(bat, []byte("@ECHO off\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range batchSpecial {
		arg := "a" + string(r) + "b"
		for _, program := range []string{shim, bat} {
			opts := fakeOptions(t, "argv", 10*time.Second)
			opts.Run = shimRun(program, []string{"-p", arg})
			_, err := NewCommand(opts)
			if !errors.Is(err, ErrCommand) || !strings.Contains(err.Error(), "cmd.exe reinterprets") {
				t.Errorf("NewCommand(%s %q) = %v, want refused", filepath.Base(program), arg, err)
			}
		}
		opts := fakeOptions(t, "argv", 10*time.Second)
		opts.Run = shimRun(self, []string{arg})
		c, err := NewCommand(opts)
		if err != nil {
			t.Fatalf("NewCommand(.exe %q) = %v", arg, err)
		}
		reply, err := openLog(t, runDir(t)).Exec(context.Background(), c, commandCall(c, "x"))
		if err != nil {
			t.Fatalf("Exec(.exe %q): %v", arg, err)
		}
		var got []string
		if err := json.Unmarshal(reply.Body, &got); err != nil || !slices.Equal(got, []string{arg}) {
			t.Errorf(".exe argv = %q (%v), want [%q]", got, err, arg)
		}
	}
}
