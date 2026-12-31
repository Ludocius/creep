package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/report"
	"github.com/Ludocius/creep/internal/verify"
)

// runGate is the gate that judges one scan (#28, ADR 0021): the mode, how
// it was chosen, and that mode's gates.* value with the layer that set it.
// A nightly scan also reads gates.pr (pr, prSource), so it never passes a
// finding the PR gate fails: a PoC the repository's own app made fail
// leaves its finding probable, and gates.pr still reads it (ADR 0020).
type runGate struct {
	mode     config.ModeChoice
	value    string
	source   string
	pr       string
	prSource string
}

// chooseGate picks the scan's mode from --mode or the CI environment and
// reads that mode's gate from the resolved layers.
func chooseGate(e env, r *config.Resolved) (runGate, error) {
	mode, err := chooseMode(e)
	if err != nil {
		return runGate{}, err
	}
	g := runGate{mode: mode}
	g.value, g.source = r.Gate(mode.Mode)
	if g.nightly() {
		g.pr, g.prSource = r.Gate(config.ModePR)
	}
	return g, nil
}

func chooseMode(e env) (config.ModeChoice, error) {
	getenv := e.deps.getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	return config.ChooseMode(e.opts.mode, getenv)
}

func (g runGate) nightly() bool { return g.mode.Mode == config.ModeNightly }

// verifies reports whether the scan builds the app and runs PoCs: only a
// nightly scan does, so a pull request scan never waits for verified
// findings, and its gate reads probable ones (#28). A pull request scan
// with sandbox.enabled says so on w.
func (g runGate) verifies(w io.Writer) bool {
	if !g.nightly() {
		fmt.Fprintln(w, "verification: pr mode builds no app and runs no PoC, so findings stay probable; --mode nightly verifies")
	}
	return g.nightly()
}

// gateVerdict is what the gate decided about one scan.
type gateVerdict struct {
	nightly bool
	rule    string // the gates.* values the findings were judged by, for the terminal summary
	// blocking holds the ID of every finding that trips a gate.
	blocking map[string]bool
}

func (v gateVerdict) exceeded() bool { return len(v.blocking) > 0 }

// judge prints the gate line on w and names each finding that trips a gate
// that judges the run (judging). In a nightly scan a finding no PoC
// template can verify (unverifiable) is also judged by gates.nightly read
// at probable: verification could never try it, so verified:high alone
// would pass it unseen, and a baseline entry is how an accepted one stops
// failing the run (ADR 0021, ADR 0022).
func (g runGate) judge(w io.Writer, v report.Verification, findings []report.Finding) (gateVerdict, error) {
	gates, err := g.judging(w, v)
	if err != nil {
		return gateVerdict{}, err
	}
	out := gateVerdict{nightly: g.nightly(), rule: g.ruleText(gates), blocking: map[string]bool{}}
	for _, gate := range gates {
		if err := gateHits(gate, findings, out.blocking); err != nil {
			return gateVerdict{}, err
		}
	}
	if !g.nightly() {
		return out, nil
	}
	gate, err := config.UnverifiedGate(g.value)
	if err != nil {
		return gateVerdict{}, err
	}
	return out, gateHits(gate, unverifiable(findings), out.blocking)
}

// gateOff is the gates.* value that never fails a run.
const gateOff = "none"

// ruleText names the values judging returned; the gate line on stderr has
// the key, the layer and the reason behind each. A gate that is off judges
// nothing, so it is no rule; "" means every gate is off.
func (g runGate) ruleText(gates []string) string {
	if !g.nightly() {
		return strings.TrimPrefix(gates[0], gateOff)
	}
	var rules []string
	if gates[0] != gateOff {
		rule := gates[0] + " (gates.nightly"
		// judge reads the same value next and returns its error.
		if read, err := config.UnverifiedGate(gates[0]); err == nil && read != gates[0] {
			rule += "; " + read + " for classes with no PoC template"
		}
		rules = append(rules, rule+")")
	}
	if gates[1] != gateOff {
		rules = append(rules, gates[1]+" (gates.pr)")
	}
	return strings.Join(rules, " or ")
}

// passedWords says what passing means: nothing, when every gate is off.
func (v gateVerdict) passedWords() string {
	switch {
	case v.rule != "":
		return "no open finding at " + v.rule
	case v.nightly:
		return "the gate is off (gates.nightly and gates.pr are none), so no finding fails the scan"
	}
	return "the gate is off (gates.pr is none), so no finding fails the scan"
}

// unverifiable are the findings whose class has no PoC template (ADR 0019),
// such as ssrf and scanner findings: no nightly scan can verify them.
func unverifiable(findings []report.Finding) []report.Finding {
	var out []report.Finding
	for _, f := range findings {
		if len(verify.TemplatesFor(f.Class)) == 0 {
			out = append(out, f)
		}
	}
	return out
}

// judging prints the gate line on w and returns the gates the findings are
// judged by. A nightly scan whose verification did not try every finding
// it should have (sandbox off or unavailable, or a PoC not run) is judged
// at probable with the gate's severity (config.UnverifiedGate), so a
// finding nothing could verify fails the run instead of passing it as
// unverified; and gates.pr judges it too, so it is never looser than a pr
// scan (ADR 0021).
func (g runGate) judging(w io.Writer, v report.Verification) ([]string, error) {
	line := fmt.Sprintf("gate: %s mode (%s): %s %q (%s)", g.mode.Mode, g.mode.Source, config.GateKey(g.mode.Mode), g.value, g.source)
	if !g.nightly() {
		fmt.Fprintln(w, escapeControl(line))
		return []string{g.value}, nil
	}
	gate, err := g.nightlyGate(v)
	if err != nil {
		return nil, err
	}
	if gate != g.value {
		line += fmt.Sprintf(" read as %q: %s", gate, unverifiedReason(v))
	}
	line += fmt.Sprintf("; gates.pr %q (%s) also applies; a finding with no PoC template is read at probable", g.pr, g.prSource)
	fmt.Fprintln(w, escapeControl(line))
	return []string{gate, g.pr}, nil
}

// nightlyGate is gates.nightly, read at probable when verification did
// not try every finding it should have.
func (g runGate) nightlyGate(v report.Verification) (string, error) {
	if unverifiedReason(v) == "" {
		return g.value, nil
	}
	return config.UnverifiedGate(g.value)
}

// unverifiedReason says why a nightly scan's verification did not try
// every finding it should have, or "" when it did. A PoC that ran and
// never verified counts as tried: its finding stays probable, which
// gates.nightly does not read and gates.pr still does (ADR 0020, ADR 0021).
func unverifiedReason(v report.Verification) string {
	switch {
	case v.Status == report.VerificationOff:
		return "verification did not run (sandbox.enabled is false)"
	case v.Status == report.VerificationUnavailable:
		return "verification unavailable (" + v.Reason + ")"
	case v.PoCs.NotRun > 0:
		return fmt.Sprintf("%d probable findings got no PoC run", v.PoCs.NotRun)
	}
	return ""
}
