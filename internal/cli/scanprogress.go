package cli

import (
	"fmt"
	"io"
	"time"
)

// Phases that print progress but have no --stats time of their own.
const (
	phaseScanners = "scanners"
	phaseVerify   = "verify"
)

// phaseProgress tells the operator which phase a scan is in after the walk
// (#572), so a slow model is not mistaken for a hung run: one line per
// phase change and, at most once per progressEvery, the requests the phase
// has sent. Like walkProgress it prints on a terminal only and only phase
// IDs and counts, never a path, a class or other repository text (threat
// model R13). Every line is whole, so a run that ends mid-phase leaves no
// partial line. A nil *phaseProgress prints nothing. runStats calls it
// under its mutex.
type phaseProgress struct {
	w       io.Writer
	cmd     string
	now     func() time.Time
	last    time.Time
	phase   string
	base    int // requests sent before this phase began
	planned int // reader hypotheses planned, 0 when unknown
}

// newPhaseProgress returns progress for cmd on stderr when stderr is a
// terminal, else nil.
func newPhaseProgress(stderr io.Writer, cmd string, now func() time.Time) *phaseProgress {
	if !isTerminal(stderr) {
		return nil
	}
	return startPhaseProgress(stderr, cmd, now)
}

func startPhaseProgress(w io.Writer, cmd string, now func() time.Time) *phaseProgress {
	if now == nil {
		now = time.Now
	}
	return &phaseProgress{w: w, cmd: cmd, now: now}
}

// enter prints the phase the scan has reached; sent is the run's count so
// far, so the phase's own count starts at zero.
func (p *phaseProgress) enter(phase string, sent int) {
	if p == nil {
		return
	}
	p.phase, p.base, p.planned, p.last = phase, sent, 0, p.now()
	fmt.Fprintf(p.w, "%s: %s\n", p.cmd, phase)
}

// leave ends the current phase: a request sent between phases, such as
// the tool canary's, is counted in no phase's line.
func (p *phaseProgress) leave() {
	if p == nil {
		return
	}
	p.phase, p.planned = "", 0
}

// plan records how many hypotheses the reader is to ask about.
func (p *phaseProgress) plan(hypotheses int) {
	if p == nil {
		return
	}
	p.planned = max(hypotheses, 0)
}

// sent prints the phase's sent requests when progressEvery has passed
// since the last line.
func (p *phaseProgress) sent(total int) {
	if p == nil || p.phase == "" {
		return
	}
	t := p.now()
	if t.Sub(p.last) < progressEvery {
		return
	}
	p.last = t
	n := max(total-p.base, 0)
	if p.planned > 0 {
		fmt.Fprintf(p.w, "%s: %s, %d requests sent, %d hypotheses planned\n", p.cmd, p.phase, n, p.planned)
		return
	}
	fmt.Fprintf(p.w, "%s: %s, %d requests sent\n", p.cmd, p.phase, n)
}
