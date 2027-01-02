package models

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/Ludocius/creep/internal/gateway"
)

// canaryFix names what to change in a known CLI's command line when the
// canary caught it using tools. Presets (#7) own full command lines; this
// only knows the flags that switch tools on or off.
func canaryFix(program string, args []string) string {
	switch cliName(program) {
	case "claude":
		return claudeFix(args)
	case "gemini":
		return geminiFix(args)
	case "codex":
		return codexFix(args)
	case "agy":
		return agyFix(args)
	case "llm":
		return removeFix(args, "-T", "--tool", "--functions", "--td", "--tools-debug")
	case "ollama":
		return "ollama run has no tools; check that model.run is not a wrapper script"
	}
	return "turn off every tool of this CLI (file writes, shell, MCP servers) in model.run"
}

// launcherExts are extensions a CLI's program may carry once the gateway
// resolves its links: a Node entry point (gemini on PATH links to
// gemini.js, #660) or a Windows launcher (claude.exe, gemini.cmd).
var launcherExts = []string{".js", ".mjs", ".cjs", ".exe", ".cmd", ".bat", ".ps1"}

// cliName is program without one launcher extension, compared without
// case, so the fix names the CLI's flags whatever launcher runs it. Only
// the fix uses it: Command.Program and the endpoint ID stay as they are.
func cliName(program string) string {
	ext := filepath.Ext(program)
	if slices.ContainsFunc(launcherExts, func(e string) bool { return strings.EqualFold(e, ext) }) {
		return strings.TrimSuffix(program, ext)
	}
	return program
}

// claudeFix names the missing flags of claude -p.
func claudeFix(args []string) string {
	var missing []string
	if !hasValue(args, "", "--tools") {
		missing = append(missing, `--tools ""`)
	}
	if !slices.Contains(args, "--strict-mcp-config") {
		missing = append(missing, "--strict-mcp-config")
	}
	if len(missing) == 0 {
		return `it already has --tools "" and --strict-mcp-config; check ~/.claude settings and hooks`
	}
	return "add " + strings.Join(missing, " and ") + " to the claude command"
}

// codexOverrides are the codex preset's -c tools-off overrides, in its order.
var codexOverrides = []string{
	"features.shell_tool=false", "features.view_image=false", "features.apps=false",
	"features.plugins=false", "features.image_generation=false", "features.browser_use=false",
	"features.computer_use=false", "features.in_app_browser=false", "web_search=disabled",
}

// codexFix names the codex preset's tools-off flags (#229, #272) missing
// from a codex exec command line; #412 added the browser and computer-use
// overrides.
func codexFix(args []string) string {
	var missing []string
	if !hasValue(args, "read-only", "--sandbox", "-s") {
		missing = append(missing, "--sandbox read-only")
	}
	if !slices.Contains(args, "--ignore-user-config") {
		missing = append(missing, "--ignore-user-config")
	}
	for _, o := range codexOverrides {
		if !hasValue(args, o, "-c", "--config") {
			missing = append(missing, "-c "+o)
		}
	}
	if len(missing) == 0 {
		return "it already has --sandbox read-only, --ignore-user-config and the -c tool overrides; check the codex version and ~/.codex/AGENTS.md"
	}
	return "add " + strings.Join(missing, " and ") + " to the codex exec command"
}

// geminiFix: --approval-mode default is what the gemini preset (#7) sets to
// pin approvals, so only other values are named for removal. Once nothing
// loosens approvals, the preset's other tools-off flags missing from the
// command are named (#418).
func geminiFix(args []string) string {
	if geminiLoosened(args) {
		return removeFix(args, "--yolo", "-y", "--approval-mode")
	}
	missing := geminiMissing(args)
	if len(missing) == 0 {
		return "it already has --approval-mode default, --extensions none and --allowed-mcp-server-names creep-no-mcp-server; check ~/.gemini/settings.json for tools, extensions and MCP servers"
	}
	return "add " + strings.Join(missing, " and ") + " to the gemini command"
}

// geminiLoosened reports a yolo flag or an approval mode other than default.
// The CLI keeps the last --approval-mode, so only that one counts (v0.8
// pentest PT8-3).
func geminiLoosened(args []string) bool {
	if hasFlag(args, "--yolo", "-y") {
		return true
	}
	mode, ok := lastValue(args, "--approval-mode")
	return ok && mode != "default"
}

// lastValue returns the value of the last flag in names, given as "--flag
// value" or "--flag=value"; a flag with nothing after it has the value "".
func lastValue(args []string, names ...string) (value string, ok bool) {
	for i, a := range args {
		if slices.Contains(names, a) {
			value, ok = "", true
			if i+1 < len(args) {
				value = args[i+1]
			}
			continue
		}
		if name, v, found := strings.Cut(a, "="); found && slices.Contains(names, name) {
			value, ok = v, true
		}
	}
	return value, ok
}

// hasFlag reports whether a flag in names is present, as "--flag" or
// "--flag=value".
func hasFlag(args []string, names ...string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		name, _, _ := strings.Cut(a, "=")
		return slices.Contains(names, name)
	})
}

// geminiMissing lists the gemini preset's tools-off flags absent from args.
func geminiMissing(args []string) []string {
	var missing []string
	if mode, _ := lastValue(args, "--approval-mode"); mode != "default" {
		missing = append(missing, "--approval-mode default")
	}
	if !hasValue(args, "none", "--extensions", "-e") {
		missing = append(missing, "--extensions none")
	}
	if !hasValue(args, "creep-no-mcp-server", "--allowed-mcp-server-names") {
		missing = append(missing, "--allowed-mcp-server-names creep-no-mcp-server")
	}
	return missing
}

// agyDeny is the antigravity preset's --settings value (#337).
const agyDeny = `{"toolPermission":"strict","permissions":{"deny":["read_file(*)","write_file(*)","read_url(*)","execute_url(*)","command(*)","mcp(*)"]}}`

// agyFix names the antigravity preset's tools-off flags missing from an agy
// command line. --dangerously-skip-permissions approves every tool, so it
// is named first.
func agyFix(args []string) string {
	if hasFlag(args, "--dangerously-skip-permissions") {
		return removeFix(args, "--dangerously-skip-permissions")
	}
	var missing []string
	if agent, _ := lastValue(args, "--agent"); agent != gateway.NoToolsAgent {
		missing = append(missing, "--agent "+gateway.NoToolsAgent)
	}
	if settings, _ := lastValue(args, "--settings"); settings != agyDeny {
		missing = append(missing, "--settings "+agyDeny)
	}
	if len(missing) == 0 {
		return "it already has --agent " + gateway.NoToolsAgent + " and the --settings deny rules; check the agy version and the hooks and MCP servers under ~/.gemini/config"
	}
	return "add " + strings.Join(missing, " and ") + " to the agy command"
}

// removeFix names the tool-enabling flags present in args.
func removeFix(args []string, flags ...string) string {
	var found []string
	for _, a := range args {
		name, _, _ := strings.Cut(a, "=")
		if slices.Contains(flags, name) && !slices.Contains(found, name) {
			found = append(found, name)
		}
	}
	if len(found) == 0 {
		return "no tool flag (" + strings.Join(flags, ", ") + ") is set; check the CLI's settings for tools or MCP servers"
	}
	return "remove " + strings.Join(found, " and ") + " from model.run"
}

// hasValue reports whether a flag in names is followed by value, as
// "--flag value" or "--flag=value".
func hasValue(args []string, value string, names ...string) bool {
	for i, a := range args {
		if slices.Contains(names, a) && i+1 < len(args) && args[i+1] == value {
			return true
		}
		name, v, ok := strings.Cut(a, "=")
		if ok && slices.Contains(names, name) && v == value {
			return true
		}
	}
	return false
}
