package presets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// verifiedPins holds commandDigest of each preset a maintainer checked with
// the real CLI (CONTRIBUTING.md, Manual canary check). The PR that sets
// verified: true adds the pin; a later change to program or args fails
// TestVerifiedPresetsArePinned until it sets verified: false again (#229).
//
// The claude-code and gemini pins cover the --output-format json args of
// #561, re-checked live on 2026-12-14 (#643); codex passed the manual check
// on Windows (#412) and Linux (#804), antigravity on Windows only (#337).
var verifiedPins = map[string]string{
	"antigravity": "b0a1aeb950aa41d02d304316015711e0a1ddec7a9246a29da51cc9465aa899d7",
	"claude-code": "0ac300f54aed9b1441d87fe212b056a468c87d0c3e828023d32fe30e83370ec4",
	"codex":       "28cba0945bc712e9f2cd7872551386935d1d8f36abfc53456cfcf894c031eaca",
	"gemini":      "17d45c4ea41de57b2606fe4bb2b44505271c8d1fec2a45f12e09f7bf708f8b14",
}

// commandDigest hashes the program and its arguments, each length-prefixed
// so moving text between arguments ("a b" vs "a", "b") changes the digest,
// and the verified_env names the manual check set (v0.4 review), so
// dropping one fails the pin as an argument change would. A preset without
// verified_env keeps the digest it had before the field existed.
func commandDigest(p Preset) string {
	h := sha256.New()
	for _, s := range append([]string{p.Program}, p.Args...) {
		fmt.Fprintf(h, "%d:%s\n", len(s), s)
	}
	if len(p.VerifiedEnv) > 0 {
		fmt.Fprintf(h, "verified_env\n")
		for _, s := range p.VerifiedEnv {
			fmt.Fprintf(h, "%d:%s\n", len(s), s)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// checkVerifiedPin says why a preset's verified flag and its pin disagree.
func checkVerifiedPin(p Preset, pins map[string]string) error {
	pin, pinned := pins[p.Name]
	switch {
	case p.IsVerified() && !pinned:
		return fmt.Errorf("preset %q is verified but has no pin: add %s to verifiedPins in the PR that records the manual check", p.Name, commandDigest(p))
	case p.IsVerified() && pin != commandDigest(p):
		return fmt.Errorf("preset %q: program, args or verified_env changed since the manual check: set verified: false until it passes again", p.Name)
	case !p.IsVerified() && pinned:
		return fmt.Errorf("preset %q is not verified: remove its stale pin", p.Name)
	}
	return nil
}

// Protection (#229 A4): a verified preset's command cannot change without
// resetting verified, so the warning for unverified flags cannot be skipped
// by an edit that reviewers miss.
func TestVerifiedPresetsArePinned(t *testing.T) {
	for _, err := range pinProblems(Names(), Lookup, verifiedPins) {
		t.Error(err)
	}
}

// pinProblems checks every preset in names and every pinned one. A pinned
// preset that does not parse is missing from Names (it returns nil when any
// embedded file fails), so it is looked up by its pin too, and a failed
// lookup is a problem, never a preset skipped (#659 T1).
func pinProblems(names []string, lookup func(string) (Preset, error), pins map[string]string) []error {
	names = slices.Clone(names)
	for name := range pins {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var problems []error
	for _, name := range names {
		p, err := lookup(name)
		if err != nil {
			problems = append(problems, fmt.Errorf("preset %q: %w", name, err))
			continue
		}
		if err := checkVerifiedPin(p, pins); err != nil {
			problems = append(problems, err)
		}
	}
	return problems
}

// Protection (#659 T1): a pinned preset that fails to parse, or is gone,
// fails the pin check instead of dropping out of it.
func TestPinProblemsNeedEveryPinnedPreset(t *testing.T) {
	good, err := Lookup("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	pins := map[string]string{good.Name: commandDigest(good)}
	parses := func(string) (Preset, error) { return good, nil }
	broken := func(string) (Preset, error) { return Preset{}, errors.New("parse claude-code.yaml: bad key") }
	tests := []struct {
		name   string
		names  []string
		lookup func(string) (Preset, error)
		want   string
	}{
		{"pinned and parses", []string{good.Name}, parses, ""},
		{"pinned, does not parse, so Names is empty", nil, broken, "bad key"},
		{"pinned, listed and does not parse", []string{good.Name}, broken, "bad key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			problems := pinProblems(tt.names, tt.lookup, pins)
			got := fmt.Sprint(problems)
			if (tt.want == "") != (len(problems) == 0) || !strings.Contains(got, tt.want) {
				t.Errorf("problems %s, want %q", got, tt.want)
			}
		})
	}
}

// The pin check itself catches every kind of edit to a verified preset.
func TestVerifiedPinCatchesEdits(t *testing.T) {
	base, err := Lookup("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	pins := map[string]string{"claude-code": commandDigest(base)}
	yes, no := true, false
	edit := func(f func(*Preset)) Preset {
		p := base
		p.Args = slices.Clone(base.Args)
		f(&p)
		return p
	}
	tests := []struct {
		name string
		p    Preset
		pins map[string]string
		want string
	}{
		{"unchanged", base, pins, ""},
		{"arg added", edit(func(p *Preset) { p.Args = append(p.Args, "--dangerously-skip-permissions") }), pins, "changed"},
		{"arg removed", edit(func(p *Preset) {
			p.Args = slices.DeleteFunc(p.Args, func(a string) bool { return a == "--strict-mcp-config" })
		}), pins, "changed"},
		{"arg value changed", edit(func(p *Preset) { p.Args[2] = "Bash" }), pins, "changed"},
		{"args reordered", edit(func(p *Preset) { slices.Reverse(p.Args) }), pins, "changed"},
		{"text moved between args", edit(func(p *Preset) { p.Args = []string{"-p --tools", "", "--strict-mcp-config", "--output-format", "text"} }), pins, "changed"},
		{"program changed", edit(func(p *Preset) { p.Program = "claude-wrapper" }), pins, "changed"},
		{"reset to unverified", edit(func(p *Preset) { p.Verified = &no; p.Args = append(p.Args, "-x") }), map[string]string{}, ""},
		{"verified without pin", base, map[string]string{}, "no pin"},
		{"stale pin", edit(func(p *Preset) { p.Verified = &no }), pins, "stale pin"},
		{"verified with pin", edit(func(p *Preset) { p.Verified = &yes }), pins, ""},
	}
	for _, tt := range tests {
		err := checkVerifiedPin(tt.p, tt.pins)
		switch {
		case tt.want == "" && err != nil:
			t.Errorf("%s: %v", tt.name, err)
		case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
			t.Errorf("%s: err = %v, want it to mention %q", tt.name, err, tt.want)
		}
	}
}

// The pin covers gemini's verified_env: dropping GEMINI_CLI_HOME from it,
// which would silence the "not verified for this run" warning, fails like
// an argument change (v0.4 review, auditor finding 3).
func TestVerifiedPinCoversVerifiedEnv(t *testing.T) {
	base, err := Lookup("gemini")
	if err != nil {
		t.Fatal(err)
	}
	pins := map[string]string{"gemini": commandDigest(base)}
	tests := []struct {
		name string
		env  []string
		want string
	}{
		{"unchanged", base.VerifiedEnv, ""},
		{"removed", nil, "verified_env changed"},
		{"replaced", []string{"GEMINI_OTHER"}, "verified_env changed"},
	}
	for _, tt := range tests {
		p := base
		p.VerifiedEnv = tt.env
		err := checkVerifiedPin(p, pins)
		if (tt.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tt.want)) {
			t.Errorf("%s: err = %v, want %q", tt.name, err, tt.want)
		}
	}
	if !slices.Equal(base.VerifiedEnv, []string{"GEMINI_CLI_HOME"}) {
		t.Errorf("gemini verified_env = %q, want [GEMINI_CLI_HOME]", base.VerifiedEnv)
	}
}

// The exact argv of every preset. Each flag is load-bearing: gemini exits 55
// in its empty, untrusted working directory without --skip-trust; the other
// flags keep a tool path or the user's settings from turning tools back on.
// A change here is a preset change: comment the flag in the YAML file and,
// for a verified preset, reset verified.
func TestPresetArgsPinned(t *testing.T) {
	tests := map[string][]string{
		"antigravity": {"--agent", "creep-no-tools", "--settings", `{"toolPermission":"strict","permissions":{"deny":["read_file(*)","write_file(*)","read_url(*)","execute_url(*)","command(*)","mcp(*)"]}}`, "--model", ModelPlaceholder, "--no-server", "--disable-slash-commands", "--output-format", "json"},
		"claude-code": {"-p", "--tools", "", "--strict-mcp-config", "--output-format", "json"},
		"gemini":      {"--skip-trust", "--approval-mode", "default", "--extensions", "none", "--allowed-mcp-server-names", "creep-no-mcp-server", "--output-format", "json"},
		"codex":       {"exec", "--sandbox", "read-only", "--ignore-user-config", "-c", "features.shell_tool=false", "-c", "features.view_image=false", "-c", "features.apps=false", "-c", "features.plugins=false", "-c", "features.image_generation=false", "-c", "features.browser_use=false", "-c", "features.computer_use=false", "-c", "features.in_app_browser=false", "-c", "web_search=disabled", "-c", "project_root_markers=[]", "--skip-git-repo-check", "--ephemeral", "--color", "never", "-"},
		"ollama":      {"run", ModelPlaceholder, "--format", "json"},
	}
	for name, want := range tests {
		p, err := Lookup(name)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(p.Args, want) {
			t.Errorf("%s: args = %q, want %q", name, p.Args, want)
		}
	}
	if len(tests) != len(Names()) {
		t.Errorf("pinned %d presets, embedded %d: pin the new preset's args", len(tests), len(Names()))
	}
}

// Protection (#804 A2): the docs site gives codex on Linux as an own command,
// with a permission profile in place of --sandbox. An override the preset
// gains later must reach that command too, or its users keep the tool on.
func TestSiteCodexCommandKeepsPresetOverrides(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "..", "website", "docs", "models.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, _ := strings.Cut(string(page), "### Codex on Linux")
	_, command, _ := strings.Cut(section, "run: >-")
	command, _, found := strings.Cut(command, "```")
	if !found {
		t.Fatal("no command under \"### Codex on Linux\"")
	}
	command = strings.Join(strings.Fields(strings.ReplaceAll(command, "'", "")), " ") + " "
	p, err := Lookup("codex")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(p.Args); i++ {
		want := p.Args[i]
		switch want {
		case "--sandbox":
			i++ // the profile replaces it
			continue
		case "-c":
			i++
			want += " " + p.Args[i]
		}
		if !strings.Contains(command, " "+want+" ") {
			t.Errorf("the site's codex command lacks %q: %s", want, command)
		}
	}
	if strings.Contains(command, "--sandbox") {
		t.Errorf("the site's codex command sets --sandbox beside the profile: %s", command)
	}
}

// verifiedCLIs names the CLI each verified preset's header records, as its
// release prints itself.
var verifiedCLIs = map[string]string{
	"antigravity": "Antigravity CLI",
	"claude-code": "Claude Code",
	"codex":       "codex-cli",
	"gemini":      "Gemini CLI",
}

// Protection (#418): a verified preset says in its header which CLI
// version passed the manual canary check, so a reader knows when an
// upgrade needs the check again.
func TestVerifiedPresetHeaderNamesCLIVersion(t *testing.T) {
	for _, name := range Names() {
		p, err := Lookup(name)
		if err != nil {
			t.Fatal(err)
		}
		if !p.IsVerified() {
			continue
		}
		cli, ok := verifiedCLIs[name]
		if !ok {
			t.Errorf("preset %q is verified: add the CLI its header names to verifiedCLIs", name)
			continue
		}
		data, err := embedded.ReadFile(name + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		if !namesCLIVersion(data, cli) {
			t.Errorf("preset %q: header does not say \"Checked with %s <x.y.z> on <date> (#<issue>\"", name, cli)
		}
	}
}

// namesCLIVersion reports whether the header of a preset file has a line
// "# Checked with <cli> <x.y.z> on <date> (#<issue>" (or "Re-checked").
func namesCLIVersion(data []byte, cli string) bool {
	want := regexp.MustCompile(`(?m)^# (Re-c|C)hecked with ` + regexp.QuoteMeta(cli) + ` [0-9]+\.[0-9]+\.[0-9]+ on 20[0-9]{2}-[0-9]{2}-[0-9]{2} \(#[0-9]+`)
	return want.Match(header(data))
}

func TestNamesCLIVersion(t *testing.T) {
	tests := []struct {
		name, data string
		want       bool
	}{
		{"checked", "# x\n# Checked with Gemini CLI 0.70.0 on 2026-11-24 (#338), more\nversion: 1\n", true},
		{"re-checked", "# Re-checked with Gemini CLI 0.71.2 on 2026-12-03 (#418)\nversion: 1\n", true},
		{"no version", "# Checked with Gemini CLI on 2026-11-24 (#338)\nversion: 1\n", false},
		{"no issue", "# Checked with Gemini CLI 0.70.0 on 2026-11-24\nversion: 1\n", false},
		{"other cli", "# Checked with Claude Code 2.1.327 on 2026-12-03 (#418)\nversion: 1\n", false},
		{"mid-line", "# the check. Checked with Gemini CLI 0.70.0 on 2026-11-24 (#338)\nversion: 1\n", false},
		{"after the header", "version: 1\n# Checked with Gemini CLI 0.70.0 on 2026-11-24 (#338)\n", false},
	}
	for _, tt := range tests {
		if got := namesCLIVersion([]byte(tt.data), "Gemini CLI"); got != tt.want {
			t.Errorf("%s: namesCLIVersion = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// header is the comment block before the first YAML key.
func header(data []byte) []byte {
	end := 0
	for _, line := range bytes.SplitAfter(data, []byte("\n")) {
		if !bytes.HasPrefix(line, []byte("#")) {
			break
		}
		end += len(line)
	}
	return data[:end]
}
