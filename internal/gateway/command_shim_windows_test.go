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
	"claude-code": {"-p", "--tools", "", "--strict-mcp-config", "--output-format", "json"},
	"gemini":      {"--skip-trust", "--approval-mode", "default", "--extensions", "none", "--allowed-mcp-server-names", "creep-no-mcp-server", "--output-format", "json"},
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

// Security (#418, #226): a cut run kills the shim's whole tree, so the
// program cmd.exe started cannot outlive it and keep writing. The run is cut
// once that program beats, through the same kill a timeout makes, so a slow
// start cannot race a fixed timeout (#756); TestExecKillsProcessTree covers
// the timeout itself.
func TestExecKillsCmdShimTree(t *testing.T) {
	mark := filepath.Join(t.TempDir(), "late-mark")
	opts := fakeOptions(t, "late", time.Minute)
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
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go cancelOnceMarked(ctx, mark, cancel)
	_, err = openLog(t, runDir(t)).Exec(ctx, c, commandCall(c, "x"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Exec = %v, want context.Canceled", err)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Fatalf("the program behind the shim never started: %v", err)
	}
	if helperBeating(t, mark) {
		t.Errorf("the program behind the shim outlived the run and still writes %s", mark)
	}
}

// cancelOnceMarked calls cancel once mark exists, or returns when ctx ends.
func cancelOnceMarked(ctx context.Context, mark string, cancel context.CancelFunc) {
	for ctx.Err() == nil {
		if _, err := os.Stat(mark); err == nil {
			cancel()
			return
		}
		time.Sleep(beatEvery)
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

// Protection (#421 tester F1, F2): Windows strips trailing dots and spaces,
// so "p.cmd." and "p.cmd " run as shims and are checked as shims; a shim
// whose own path holds a character cmd.exe reinterprets is refused too.
func TestNewCommandRefusesBatchShimSpellings(t *testing.T) {
	type row struct {
		name, program string
		args          []string
		want          string
	}
	shim := writeShim(t)
	tests := []row{
		{"trailing dot", shim + ".", []string{"a|b"}, "cmd.exe reinterprets"},
		{"trailing space", shim + " ", []string{"a|b"}, "cmd.exe reinterprets"},
		{"trailing dots and spaces", shim + ". .", []string{"%PATH%"}, "cmd.exe reinterprets"},
	}
	for _, dir := range []string{"Tom&Jerry", "50%", "a^b", "hi!"} {
		program := filepath.Join(t.TempDir(), dir, "fakecli.cmd")
		if err := os.MkdirAll(filepath.Dir(program), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(program, []byte("@ECHO off\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		tests = append(tests, row{"path " + dir, program, []string{"-p"}, "program's path holds"})
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := fakeOptions(t, "argv", 10*time.Second)
			opts.Run = shimRun(tt.program, tt.args)
			_, err := NewCommand(opts)
			if !errors.Is(err, ErrCommand) || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("NewCommand(%q) = %v, want %q", tt.program, err, tt.want)
			}
		})
	}
}

// Go's own escaping for an .exe (#421 tester F3): a quote, a trailing
// backslash and a space next to each other arrive unchanged.
func TestExecExeKeepsQuotesAndBackslashes(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{`a "b\`, `c d\`, `\\server\x y\`, `"`, ""}
	opts := fakeOptions(t, "argv", 10*time.Second)
	opts.Run = shimRun(self, args)
	c, err := NewCommand(opts)
	if err != nil {
		t.Fatal(err)
	}
	reply, err := openLog(t, runDir(t)).Exec(context.Background(), c, commandCall(c, "x"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	if err := json.Unmarshal(reply.Body, &got); err != nil || !slices.Equal(got, args) {
		t.Errorf("argv = %q (%v), want %q", got, err, args)
	}
}
