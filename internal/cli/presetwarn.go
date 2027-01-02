package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/presets"
)

// warnPreset tells the operator, in one line before anything is sent, what
// the selected preset does not guarantee. An unverified preset's flags were
// never checked against the real CLI by a maintainer, and a verified one
// whose check set an environment variable (verified_env) is unverified for
// a run that does not pass it. A preset whose CLI can
// read the host is outside what the tool canary sees (writes and commands
// that leave files): a prompt injection in scanned code could make the CLI
// read a secret and put it in a prompt to its provider, past redaction. A
// preset whose CLI keeps every prompt on disk leaves the scanned code there.
func warnPreset(w io.Writer, m config.Model) {
	warnPresetEnv(w, m, os.Getenv)
}

func warnPresetEnv(w io.Writer, m config.Model, getenv func(string) string) {
	if m.Preset == "" {
		return
	}
	p, err := presets.Lookup(m.Preset)
	if err != nil {
		return
	}
	warnPresetFor(w, p, m.Env, getenv)
}

// warnPresetFor is warnPresetEnv for a preset already looked up.
func warnPresetFor(w io.Writer, p presets.Preset, env []string, getenv func(string) string) {
	var parts []string
	switch {
	case !p.IsVerified():
		parts = append(parts, "is not verified against the real CLI by a maintainer (the tool canary still runs; see CONTRIBUTING.md, Model presets)")
	case !p.VerifiedFor(env, getenv):
		parts = append(parts, "is not verified for this run: the maintainer's check set "+strings.Join(p.VerifiedEnv, ", ")+
			" (an isolated home), which model.env does not pass with a value (the tool canary still runs; ADR 0015)")
	}
	if p.HostReads == presets.HostReadsUnbounded {
		parts = append(parts, "can read files outside its empty working directory: "+p.HostReadsDetail+
			"; scanned code could steer it to read host secrets and send them unredacted to the model provider, or to any address its web tools reach, outside creep's redaction and egress.log (accepted risk, ADR 0015)")
	}
	advice := ""
	if len(parts) > 0 {
		advice = "; for untrusted code prefer the claude-code preset"
	}
	if p.KeepsPrompts != "" {
		parts = append(parts, "keeps a copy on this disk of every prompt creep sends, your redacted code included, "+p.KeepsPrompts)
	}
	if len(parts) == 0 {
		return
	}
	msg := fmt.Sprintf("warning: preset %q %s%s", p.Name, strings.Join(parts, ", and "), advice)
	fmt.Fprintln(w, escapeControl(msg))
}
