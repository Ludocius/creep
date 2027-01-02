package termview

import (
	"io"
	"regexp"
	"sync"
	"time"

	"github.com/Ludocius/creep/internal/exitcode"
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

// Live is the scan's stderr on a terminal: it keeps the progress trail
// (#809) as the last line and prints everything else above it, so no other
// code has to know the trail is there. Only its own goroutine draws. The
// scan's goroutines tell it where they are under state, which is never
// held during a write, so a stalled terminal never delays a model call. A
// nil *Live ignores everything.
//
// It prints phase IDs, counts, times and fixed words, never text from the
// scanned repository (threat model R13).
type Live struct {
	now func() time.Time

	mu     sync.Mutex // orders the writes; taken before state
	out    io.Writer
	color  bool
	trail  *trail
	width  func() int // nil keeps the first
	shown  string     // the trail line on screen, "" for none
	drawn  time.Time
	held   bool // a prompt is open
	broken bool // the last text printed did not end its line
	closed bool

	state sync.Mutex
	at    trailState

	stop func() // ends the drawing goroutine and waits for it
}

// NewLive is a live line on out for a run with phases. A nil now is the
// system clock; width, when not nil, is asked for the columns per redraw, so
// a resize is followed.
func NewLive(out io.Writer, style Style, phases Phases, now func() time.Time, width func() int) *Live {
	if now == nil {
		now = time.Now
	}
	return &Live{now: now, out: out, color: style.Color, width: width, trail: newTrail(phases, style, now()),
		at: trailState{phase: -1, entered: map[int]bool{}}, stop: func() {}}
}

// Start draws a frame per tick until Done, Failed or Close.
func (l *Live) Start() {
	t := time.NewTicker(frameEvery)
	l.follow(t.C, t.Stop)
}

func (l *Live) follow(ticks <-chan time.Time, stopTicks func()) {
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
func (l *Live) frame() {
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

func (l *Live) resize() {
	if l.width != nil {
		l.trail.style.Width = l.width()
	}
}

// over moves to the start of the trail line on screen, to write over it.
func (l *Live) over() string {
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
func (l *Live) Write(p []byte) (int, error) {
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
func (l *Live) hold() (release func()) {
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

func (l *Live) eraseLocked() {
	if l.shown != "" {
		_, _ = io.WriteString(l.out, ansiUp+ansiErase)
		l.shown = ""
	}
}

// HoldPrompt keeps the trail off the screen while prompt asks, when w is
// a live line. A nil prompt, which never asks, stays nil.
func HoldPrompt(w io.Writer, prompt func(endpoint string) (bool, error)) func(endpoint string) (bool, error) {
	l, ok := w.(*Live)
	if !ok || prompt == nil {
		return prompt
	}
	return func(endpoint string) (bool, error) {
		release := l.hold()
		ok, err := prompt(endpoint)
		if !ok || err != nil {
			l.Close() // the run ends here, and no Enter may have ended the prompt's line
		}
		release()
		return ok, err
	}
}

// update changes the state; it never waits for the terminal.
func (l *Live) update(change func(*trailState)) {
	if l == nil {
		return
	}
	l.state.Lock()
	defer l.state.Unlock()
	if l.at.end == "" {
		change(&l.at)
	}
}

func (l *Live) snapshot() trailState {
	l.state.Lock()
	defer l.state.Unlock()
	s := l.at
	s.entered = make(map[int]bool, len(l.at.entered))
	for i := range l.at.entered {
		s.entered[i] = true
	}
	return s
}

// Enter moves the trail to a phase; one it does not have changes nothing.
func (l *Live) Enter(phase string) {
	l.update(func(s *trailState) {
		// phases never changes, so reading it needs no lock.
		if i := l.trail.phaseIndex(phase); i >= 0 {
			s.phase, s.entered[i] = i, true
		}
	})
}

// Sent is how many requests the whole run has sent.
func (l *Live) Sent(total int) { l.update(func(s *trailState) { s.sent = total }) }

// Plan is how many questions the asking phase has; 0 when unknown.
func (l *Live) Plan(questions int) {
	l.update(func(s *trailState) { s.planned = max(questions, 0) })
}

// Answered counts one of them answered.
func (l *Live) Answered() { l.update(func(s *trailState) { s.asked++ }) }

// StopAt ends the trail at the phase the run is in, with a fixed reason;
// the first reason stands.
func (l *Live) StopAt(reason string) {
	l.update(func(s *trailState) { s.end, s.stopped = reason, true })
}

// Failed is StopAt for a run that ends in an error: the exit code's fixed
// words, never the error's own text.
func (l *Live) Failed(code int) {
	reason := "error"
	if code == exitcode.ModelOrSandbox {
		reason = "model or sandbox error"
	}
	l.StopAt(reason)
	l.finish()
}

// Done ends a run that went through every phase.
func (l *Live) Done(incomplete bool) {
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
func (l *Live) finish() {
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

// Close takes an unfinished trail off the screen; after finish it does
// nothing.
func (l *Live) Close() {
	if l == nil {
		return
	}
	l.stop()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.eraseLocked()
	l.closed = true
}
