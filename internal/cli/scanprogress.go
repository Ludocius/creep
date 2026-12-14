package cli

import (
	"fmt"
	"io"
	"sync"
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
// has sent and those still in flight (#605). Like walkProgress it prints on
// a terminal only and only phase IDs and counts, never a path, a class or
// other repository text (threat model R13). Every line is whole, so a run
// that ends mid-phase leaves no partial line. A nil *phaseProgress prints
// nothing.
//
// Its methods only build lines: runStats calls them under its mutex and
// writes the line after the unlock (runStats.emit), so a stalled terminal
// never holds the stats lock.
type phaseProgress struct {
	w       io.Writer
	out     sync.Mutex // orders the writes; taken before runStats.mu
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

// enter returns the line for the phase the scan has reached; sent is the
// run's count so far, so the phase's own count starts at zero.
func (p *phaseProgress) enter(phase string, sent int) string {
	if p == nil {
		return ""
	}
	p.phase, p.base, p.planned, p.last = phase, sent, 0, p.now()
	return fmt.Sprintf("%s: %s\n", p.cmd, phase)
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

// sent returns the phase's count line when a request has finished and
// progressEvery has passed since the last line, else "".
func (p *phaseProgress) sent(total, inFlight int) string {
	if p == nil {
		return ""
	}
	return p.counts(p.now(), total, inFlight, false)
}

// tick returns the count line while a request is in flight and
// progressEvery has passed between the last line and the tick's time t,
// else "": a single slow call, which finishes no request, still shows the
// run is alive (#605).
func (p *phaseProgress) tick(t time.Time, total, inFlight int) string {
	return p.counts(t, total, inFlight, true)
}

func (p *phaseProgress) counts(t time.Time, total, inFlight int, needInFlight bool) string {
	if p == nil || p.phase == "" || (needInFlight && inFlight <= 0) {
		return ""
	}
	if t.Sub(p.last) < progressEvery {
		return ""
	}
	p.last = t
	line := fmt.Sprintf("%s: %s, %d requests sent", p.cmd, p.phase, max(total-p.base, 0))
	if inFlight > 0 {
		line += fmt.Sprintf(", %d in flight", inFlight)
	}
	if p.planned > 0 {
		line += fmt.Sprintf(", %d hypotheses planned", p.planned)
	}
	return line + "\n"
}
