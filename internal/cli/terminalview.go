package cli

import (
	"io"
	"slices"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/report"
	"github.com/Ludocius/creep/internal/termview"
)

// termStyle is the look (#809) of w, a command's output.
func (d scanDeps) termStyle(w io.Writer) termview.Style {
	detect, getenv := d.terminal, d.getenv
	if detect == nil {
		detect = termview.Detect
	}
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	if r, ok := w.(*recordingWriter); ok {
		w = r.w // Run wraps stdout to notice a lost write
	}
	return termview.NewStyle(detect(w), getenv)
}

// startLive puts the live line in front of the scan's stderr on a terminal
// that can show it, and returns the writer the scan prints to. At
// log.level warn or error there is no progress, so none starts.
func (s *session) startLive(e env) io.Writer {
	out := e.stderr
	style := e.deps.termStyle(out)
	if !style.Live || s.log.info() == io.Discard {
		return e.stderr
	}
	s.live = termview.NewLive(out, style, trailPhases(s.cfg, s.gate.nightly()), e.deps.now,
		func() int { return e.deps.termStyle(out).Width })
	s.live.Start()
	return s.live
}

// errOut is the scan's stderr: the live line while there is one.
func (s *session) errOut(stderr io.Writer) io.Writer {
	if s.live == nil {
		return stderr
	}
	return s.live
}

// trailPhases are the phases this run has, by the IDs the scan enters them
// with.
func trailPhases(cfg config.Config, nightly bool) termview.Phases {
	phases := []string{phaseWalk, phaseCalibrate, phaseDiscover, phaseRead}
	if len(cfg.Scanners.Enabled) > 0 {
		phases = append(phases, phaseScanners)
	}
	if cfg.Sandbox.Enabled && nightly {
		phases = append(phases, phaseVerify)
	}
	return termview.Phases{Names: append(phases, phaseReport), Asking: phaseRead}
}

// trailPhase is where the trail draws a phase: plan takes no visible time
// and is drawn as the start of read.
func trailPhase(name string) string {
	if name == phasePlan {
		return phaseRead
	}
	return name
}

// verdictOf is what the terminal summary says about rep. The caller adds
// how the run ended and the terminal's look.
func verdictOf(rep *report.Report, gate gateVerdict, written []string, l estimate.Limits) termview.Verdict {
	v := termview.Verdict{
		Report: rep, Gaps: make([]string, len(rep.Findings)), Written: written, ReadClasses: readClasses,
		Gate: termview.Gate{Nightly: gate.nightly, Rule: gate.rule, Blocking: gate.blocking},
	}
	for i, f := range rep.Findings {
		v.Gaps[i] = findingGap(f)
		v.PartialSlice = v.PartialSlice || v.Gaps[i] == reasonPartialSlice
	}
	if rep.Run.Incomplete {
		v.Why, v.Steps = reasonText(rep.Run.Reason), incompleteSteps(rep.Run.Reason, l)
	}
	if json := stateDir + "/" + reportNames["json"]; slices.Contains(written, json) {
		v.JSONReport = json
	}
	return v
}
