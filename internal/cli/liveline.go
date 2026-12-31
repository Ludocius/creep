package cli

import (
	"io"
	"regexp"
	"sync"
	"time"

	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
)

// Redraw times: frames come a little slower than minRedraw, so a tick that
// lands early is not dropped, and never more than 10 redraws a second.
const (
	minRedraw  = 100 * time.Millisecond
	frameEvery = 110 * time.Millisecond
)

// ANSI sequences of the live line. It always ends in a newline and is
// redrawn from the line above the cursor, so whatever kills creep, Ctrl-C
// included, leaves a whole line and the cursor under it, never hidden.
// Wrapping is off while it is written, so a terminal narrower than creep
// believes cuts the line instead of wrapping it.
const (
	ansiUp     = "\x1b[1A\r"
	ansiErase  = "\x1b[K"
	ansiNoWrap = "\x1b[?7l"
	ansiWrap   = "\x1b[?7h"
)

// liveLine is the scan's stderr on a terminal: it keeps the progress trail
// (#809) as the last line and prints everything else above it, so no other
// code has to know the trail is there. Only its own goroutine draws. The
// scan's goroutines tell it where they are under state, which is never
// held during a write, so a stalled terminal never delays a model call. A
// nil *liveLine ignores everything.
//
// It prints phase IDs, counts, times and fixed words, never text from the
// scanned repository (threat model R13).
type liveLine struct {
	now func() time.Time

	mu     sync.Mutex // orders the writes; taken before state
	out    io.Writer
	color  bool
	trail  *trail
	width  func() int // asked per redraw, so a resize is followed; nil keeps the first
	shown  string     // the trail line on screen, "" for none
	drawn  time.Time
	held   bool // a prompt is open
	broken bool // the last text printed did not end its line
	closed bool

	state sync.Mutex
	at    trailState

	stop func() // ends the drawing goroutine and waits for it
}

func newLiveLine(out io.Writer, style termStyle, phases []string, now func() time.Time) *liveLine {
	if now == nil {
		now = time.Now
	}
	return &liveLine{now: now, out: out, color: style.color, trail: newTrail(phases, style, now()),
		at: trailState{phase: -1, entered: map[int]bool{}}, stop: func() {}}
}

// start draws a frame per tick until finish or close.
func (l *liveLine) start() {
	t := time.NewTicker(frameEvery)
	l.follow(t.C, t.Stop)
}

func (l *liveLine) follow(ticks <-chan time.Time, stopTicks func()) {
	quit, ended := make(chan struct{}), make(chan struct{})
	l.stop = sync.OnceFunc(func() {
		stopTicks()
		close(quit)
		<-ended
	})
	go func() {
		defer close(ended)
		for {
			select {
			case <-quit:
				return
			case <-ticks:
				l.frame()
			}
		}
	}()
}

// frame draws the trail when it changed, at most once per minRedraw.
func (l *liveLine) frame() {
	l.mu.Lock()
	defer l.mu.Unlock()
	t := l.now()
	if l.held || l.broken || l.closed || (!l.drawn.IsZero() && t.Sub(l.drawn) < minRedraw) {
		return
	}
	l.resize()
	line := l.trail.frame(t, l.snapshot())
	if line == "" || line == l.shown {
		return
	}
	_, _ = io.WriteString(l.out, l.over()+drawn(line))
	l.shown, l.drawn = line, t
}

func (l *liveLine) resize() {
	if l.width != nil {
		l.trail.style.width = l.width()
	}
}

// over moves to the start of the trail line on screen, to write over it.
func (l *liveLine) over() string {
	if l.shown == "" {
		return ""
	}
	return ansiUp
}

func drawn(line string) string {
	return ansiNoWrap + line + ansiWrap + ansiErase + "\n"
}

// Write prints p above the trail, in one write that also puts the trail
// back under it unless that would be one redraw too many; the next frame
// then does.
func (l *liveLine) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(p) == 0 {
		return 0, nil
	}
	text := l.over()
	if text != "" {
		text += ansiErase
	}
	text += string(emphasize(p, l.color))
	l.broken = p[len(p)-1] != '\n'
	back, t := l.shown, l.now()
	l.shown = ""
	if back != "" && !l.broken && !l.held && t.Sub(l.drawn) >= minRedraw {
		text += drawn(back)
		l.shown, l.drawn = back, t
	}
	if _, err := io.WriteString(l.out, text); err != nil {
		return 0, err
	}
	return len(p), nil
}

// messageLabel finds the label of creep's own messages, at their start, so
// nothing quoted inside one is styled.
var messageLabel = regexp.MustCompile(`^((?:creep[a-z ]*|sandbox): )(warning|error): `)

// emphasize makes the label of a message stand out and changes no word: a
// warning is bold, since in red it read as a failed scan; an error is red.
func emphasize(p []byte, color bool) []byte {
	m := messageLabel.FindSubmatch(p)
	if m == nil {
		return p
	}
	style := "\x1b[1m"
	if string(m[2]) == "error" {
		if !color {
			return p
		}
		style = red
	}
	head := string(m[1]) + style + string(m[2]) + reset
	return append([]byte(head), p[len(m[1])+len(m[2]):]...)
}

// hold takes the trail off the screen until release, for a prompt whose
// answer the user types.
func (l *liveLine) hold() (release func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.eraseLocked()
	l.held = true
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.held, l.broken = false, false // the answer's Enter ended the prompt's line
	}
}

func (l *liveLine) eraseLocked() {
	if l.shown != "" {
		_, _ = io.WriteString(l.out, ansiUp+ansiErase)
		l.shown = ""
	}
}

// holdPrompt keeps the trail off the screen while prompt asks, when w is
// a live line.
func holdPrompt(w io.Writer, prompt gateway.Prompt) gateway.Prompt {
	l, ok := w.(*liveLine)
	if !ok {
		return prompt
	}
	return func(endpoint string) (bool, error) {
		release := l.hold()
		ok, err := prompt(endpoint)
		if !ok || err != nil {
			l.close() // the run ends here, and no Enter may have ended the prompt's line
		}
		release()
		return ok, err
	}
}

// update changes the state; it never waits for the terminal.
func (l *liveLine) update(change func(*trailState)) {
	if l == nil {
		return
	}
	l.state.Lock()
	defer l.state.Unlock()
	if l.at.end == "" {
		change(&l.at)
	}
}

func (l *liveLine) snapshot() trailState {
	l.state.Lock()
	defer l.state.Unlock()
	s := l.at
	s.entered = make(map[int]bool, len(l.at.entered))
	for i := range l.at.entered {
		s.entered[i] = true
	}
	return s
}

func (l *liveLine) enter(phase string) {
	l.update(func(s *trailState) {
		// phases never changes, so reading it needs no lock.
		if i := l.trail.phaseIndex(phase); i >= 0 {
			s.phase, s.entered[i] = i, true
		}
	})
}

func (l *liveLine) sent(total int) { l.update(func(s *trailState) { s.sent = total }) }
func (l *liveLine) plan(questions int) {
	l.update(func(s *trailState) { s.planned = max(questions, 0) })
}
func (l *liveLine) answered() { l.update(func(s *trailState) { s.asked++ }) }

// stopAt ends the trail at the phase the run is in, with a fixed reason;
// the first reason stands.
func (l *liveLine) stopAt(reason string) {
	l.update(func(s *trailState) { s.end, s.stopped = reason, true })
}

// failed is stopAt for a run that ends in an error: the exit code's fixed
// words, never the error's own text.
func (l *liveLine) failed(code int) {
	reason := "error"
	if code == exitcode.ModelOrSandbox {
		reason = "model or sandbox error"
	}
	l.stopAt(reason)
	l.finish()
}

// done ends a run that went through every phase.
func (l *liveLine) done(incomplete bool) {
	l.update(func(s *trailState) {
		s.end = "done"
		if incomplete {
			s.end = "done, but incomplete"
		}
	})
	l.finish()
}

// finish draws the end of the run at once, waiting for no frame, and
// leaves that line on screen. What is written after it goes straight out.
func (l *liveLine) finish() {
	if l == nil {
		return
	}
	l.stop()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return
	}
	l.resize()
	line := l.trail.frame(l.now(), l.snapshot())
	if line != "" && !l.broken {
		_, _ = io.WriteString(l.out, l.over()+drawn(line))
	}
	l.shown, l.closed = "", true
}

// close takes an unfinished trail off the screen; after finish it does
// nothing.
func (l *liveLine) close() {
	if l == nil {
		return
	}
	l.stop()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.eraseLocked()
	l.closed = true
}

// startLive puts the live line in front of the scan's stderr on a terminal
// that can show it, and returns the writer the scan prints to. At
// log.level warn or error there is no progress, so none starts.
func (s *session) startLive(e env) io.Writer {
	out := e.stderr
	style := e.deps.termStyle(out)
	if !style.live || s.log.info() == io.Discard {
		return e.stderr
	}
	s.live = newLiveLine(e.stderr, style, trailPhases(s.cfg, s.gate.nightly()), e.deps.now)
	s.live.width = func() int { return e.deps.termStyle(out).width }
	s.live.start()
	return s.live
}

// errOut is the scan's stderr: the live line while there is one.
func (s *session) errOut(stderr io.Writer) io.Writer {
	if s.live == nil {
		return stderr
	}
	return s.live
}
