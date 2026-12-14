package presets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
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
// #561 changed the args of claude-code and gemini (--output-format json),
// so both are unverified until the live re-check (#454) and their pins
// come back with it.
var verifiedPins = map[string]string{}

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
	for _, name := range Names() {
		p, err := Lookup(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkVerifiedPin(p, verifiedPins); err != nil {
			t.Error(err)
		}
	}
}

// The pin check itself catches every kind of edit to a verified preset.
func TestVerifiedPinCatchesEdits(t *testing.T) {
	base, err := Lookup("claude-code")
	if err != nil {
		t.Fatal(err)
	}
	yes, no := true, false
	base.Verified = &yes // as checked by hand (#7); #561 reset it until the re-check
	pins := map[string]string{"claude-code": commandDigest(base)}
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
	if base.IsVerified() && !slices.Equal(base.VerifiedEnv, []string{"GEMINI_CLI_HOME"}) {
		t.Errorf("gemini verified_env = %q, want [GEMINI_CLI_HOME]", base.VerifiedEnv)
	}
	yes := true
	base.Verified, base.VerifiedEnv = &yes, []string{"GEMINI_CLI_HOME"} // as checked in #338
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
}

// The exact argv of every preset. Each flag is load-bearing: gemini exits 55
// in its empty, untrusted working directory without --skip-trust; the other
// flags keep a tool path or the user's settings from turning tools back on.
// A change here is a preset change: comment the flag in the YAML file and,
// for a verified preset, reset verified.
func TestPresetArgsPinned(t *testing.T) {
	tests := map[string][]string{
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

// verifiedCLIs names the CLI each verified preset's header records, as its
// release prints itself.
var verifiedCLIs = map[string]string{
	"claude-code": "Claude Code",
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
