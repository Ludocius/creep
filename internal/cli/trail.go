package cli

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Ludocius/creep/internal/config"
)

// trailState is what the scan has reached, told by its own goroutines.
type trailState struct {
	phase   int          // index in phases, -1 before the first
	entered map[int]bool // phases that ran, so one that did not is never drawn done
	sent    int          // requests of the whole run
	planned int          // questions the reader is to ask, 0 when unknown
	asked   int
	end     string // why the run ended, "" while it runs
	stopped bool   // it ended early, at phase
}

// trailPhases are the phases this run has, by the IDs the scan enters them
// with. plan takes no visible time and is drawn as the start of read.
func trailPhases(cfg config.Config, nightly bool) []string {
	phases := []string{phaseWalk, phaseCalibrate, phaseDiscover, phaseRead}
	if len(cfg.Scanners.Enabled) > 0 {
		phases = append(phases, phaseScanners)
	}
	if cfg.Sandbox.Enabled && nightly {
		phases = append(phases, phaseVerify)
	}
	return append(phases, phaseReport)
}

// Motion of the eyes (#809). Times are the display's own: the scan never
// waits for a frame.
const (
	activeGap  = 8 // cells between the running phase and the next
	idleGap    = 3
	eyesWidth  = 2
	lastCell   = activeGap - eyesWidth
	paceFrames = 3 // frames per cell when no total is known
	runOutStep = 2 // cells per frame once the phase has ended
	runOutMax  = 400 * time.Millisecond
	blinkEvery = 3 * time.Second
	longForm   = 90 // least columns for the whole trail
)

// trail draws the phases and a pair of eyes that crawl along them. It holds
// only what is on display, which may lag behind the state by runOutMax.
type trail struct {
	phases  []string
	style   termStyle
	began   time.Time
	phase   int
	pos     int // cell of the eyes in the active gap
	dir     int
	frames  int
	leaving time.Time // when the display first saw the phase over; zero if not
	next    int       // the phase it saw then
	blinked time.Time
}

func newTrail(phases []string, style termStyle, began time.Time) *trail {
	return &trail{phases: phases, style: style, began: began, phase: -1, dir: 1, blinked: began}
}

// frame moves the display one frame towards s and returns its line, "" when
// no phase has begun.
func (tr *trail) frame(t time.Time, s trailState) string {
	if s.phase < 0 {
		return ""
	}
	tr.advance(t, s)
	open := true
	if s.end == "" && t.Sub(tr.blinked) >= blinkEvery {
		tr.blinked, open = t, false
	}
	return tr.render(t, s, open)
}

func (tr *trail) advance(t time.Time, s trailState) {
	switch {
	case s.end != "" && s.phase == tr.phase:
		return
	case s.phase != tr.phase:
		tr.leave(t, s)
		return
	case s.phase == len(tr.phases)-1:
		return // report is the last stop: no gap to cross
	case tr.phases[tr.phase] == phaseRead && s.planned > 0:
		share := min(s.asked, s.planned) * lastCell / s.planned
		if tr.pos < share {
			tr.pos++
		}
		return
	}
	if tr.frames++; tr.frames%paceFrames != 0 {
		return
	}
	if next := tr.pos + tr.dir; next < 0 || next > lastCell {
		tr.dir = -tr.dir
	}
	tr.pos += tr.dir
}

// leave runs the eyes out of the gap of a phase that is over, then starts
// the next one. It gives up when the run ended, when that phase is over
// too, or after runOutMax.
func (tr *trail) leave(t time.Time, s trailState) {
	if tr.leaving.IsZero() {
		tr.leaving, tr.next = t, s.phase
	}
	skip := s.end != "" || tr.phase < 0 || s.phase != tr.next || t.Sub(tr.leaving) >= runOutMax
	if !skip && tr.pos < lastCell {
		tr.pos = min(tr.pos+runOutStep, lastCell)
		return
	}
	tr.phase, tr.pos, tr.dir, tr.frames, tr.leaving = s.phase, 0, 1, 0, time.Time{}
}

// marks are the characters of the trail.
type marks struct{ line, dot, eyes, shut, cross, sep string }

func (tr *trail) marks() marks {
	if tr.style.unicode {
		return marks{line: "━", dot: "·", eyes: "●●", shut: "──", cross: "××", sep: " · "}
	}
	return marks{line: "=", dot: ".", eyes: "oo", shut: "--", cross: "xx", sep: " - "}
}

func (tr *trail) render(t time.Time, s trailState, open bool) string {
	tail := tr.tail(s) + tr.marks().sep + elapsed(t.Sub(tr.began))
	forms := [][]segment{tr.short(s, open)}
	if tr.style.width >= longForm {
		forms = [][]segment{tr.whole(s, open), forms[0]}
	}
	for _, segs := range forms {
		segs = append(segs, segment{"   " + tail, ""})
		if segmentsWidth(segs) < tr.style.width {
			return tr.paint(segs)
		}
	}
	return cutColumns(tail, max(tr.style.width-1, 1))
}

// tail is the counts beside the trail, or why the run ended.
func (tr *trail) tail(s trailState) string {
	switch {
	case s.stopped:
		return "stopped: " + s.end
	case s.end != "":
		return s.end
	case tr.phases[tr.phase] == phaseRead && s.planned > 0:
		return fmt.Sprintf("%d of %s", min(s.asked, s.planned), count(s.planned, "question"))
	}
	return count(s.sent, "request")
}

// segment is a piece of the line in one color.
type segment struct{ text, color string }

func (tr *trail) paint(segs []segment) string {
	var b strings.Builder
	p := palette{on: tr.style.color}
	for _, s := range segs {
		b.WriteString(p.paint(s.text, s.color))
	}
	return b.String()
}

// segmentsWidth measures the line with the eyes counted twice: some East
// Asian terminals draw them two columns wide.
func segmentsWidth(segs []segment) int {
	n := 0
	for _, s := range segs {
		n += len([]rune(s.text)) + strings.Count(s.text, "●") + strings.Count(s.text, "×")
	}
	return n
}

func (tr *trail) whole(s trailState, open bool) []segment {
	m := tr.marks()
	finished := s.end != "" && !s.stopped
	var segs []segment
	for i, name := range tr.phases {
		last := i == len(tr.phases)-1
		done := s.entered[i] && (i < tr.phase || finished)
		switch {
		case done && last:
			segs = append(segs, segment{name, blue}, segment{" " + m.eyes, green})
		case done:
			segs = append(segs, segment{name + " " + strings.Repeat(m.line, idleGap) + " ", blue})
		case i == tr.phase:
			segs = append(segs, tr.active(s, open)...)
			if !last {
				segs = append(segs, segment{" ", ""})
			}
		case last:
			segs = append(segs, segment{name, dim})
		default:
			segs = append(segs, segment{name + " " + strings.Repeat(m.dot, idleGap) + " ", dim})
		}
	}
	return segs
}

// short is the form for a narrow terminal: the current phase only.
func (tr *trail) short(s trailState, open bool) []segment {
	if s.end != "" && !s.stopped {
		return []segment{{tr.phases[tr.phase], blue}, {" " + tr.marks().eyes, green}}
	}
	return tr.active(s, open)
}

// active is the running phase and the gap the eyes are in. Only a known
// total leaves a trail behind them: without one they pace, and a trail
// that shrank would look like lost progress.
func (tr *trail) active(s trailState, open bool) []segment {
	m := tr.marks()
	eyes := segment{m.eyes, green}
	switch {
	case s.stopped:
		eyes = segment{m.cross, red}
	case !open:
		eyes.text = m.shut
	}
	name := segment{tr.phases[tr.phase] + " ", ""}
	if tr.phase == len(tr.phases)-1 {
		return []segment{name, eyes}
	}
	behind := segment{strings.Repeat(m.dot, tr.pos), dim}
	if (tr.phases[tr.phase] == phaseRead && s.planned > 0) || !tr.leaving.IsZero() {
		behind = segment{strings.Repeat(m.line, tr.pos), blue}
	}
	return []segment{name, behind, eyes, {strings.Repeat(m.dot, lastCell-tr.pos), dim}}
}

// phaseIndex places a phase ID on the trail; -1 for one it does not draw.
func (tr *trail) phaseIndex(name string) int {
	if name == phasePlan {
		name = phaseRead
	}
	return slices.Index(tr.phases, name)
}

// elapsed is a duration in whole seconds: 38s, 1m02s, 1h00m05s.
func elapsed(d time.Duration) string {
	s := max(int64(d/time.Second), 0)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm%02ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh%02dm%02ds", s/3600, s/60%60, s%60)
}
