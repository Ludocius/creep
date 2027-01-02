package termview

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/exitcode"
)

// screen is a terminal of a fixed width that knows only the sequences the
// live line may send; any other fails the test, so none can hide the
// cursor. It counts writes.
type screen struct {
	t      *testing.T
	width  int
	rows   []string
	cur    []rune
	noWrap bool
	writes int
}

var sgr = regexp.MustCompile(`^\x1b\[[0-9;]*m`)

func (s *screen) Write(p []byte) (int, error) {
	s.writes++
	text := string(p)
	for len(text) > 0 {
		switch {
		case strings.HasPrefix(text, ansiUp):
			if len(s.cur) > 0 || len(s.rows) == 0 {
				s.t.Errorf("cursor up from inside a line or off the screen: %q", p)
				return len(p), nil
			}
			s.cur, s.rows = []rune(s.rows[len(s.rows)-1]), s.rows[:len(s.rows)-1]
			text = s.overwrite(text[len(ansiUp):])
			continue
		case strings.HasPrefix(text, ansiErase):
			text = text[len(ansiErase):]
		case strings.HasPrefix(text, ansiNoWrap):
			s.noWrap, text = true, text[len(ansiNoWrap):]
		case strings.HasPrefix(text, ansiWrap):
			s.noWrap, text = false, text[len(ansiWrap):]
		case sgr.MatchString(text):
			text = text[len(sgr.FindString(text)):]
		case text[0] == '\n':
			s.rows, s.cur, text = append(s.rows, string(s.cur)), nil, text[1:]
		case text[0] < 0x20:
			s.t.Errorf("unexpected control sequence in %q", p)
			return len(p), nil
		default:
			r := []rune(text)[0]
			text = text[len(string(r)):]
			if len(s.cur) == s.width {
				if s.noWrap {
					continue
				}
				s.rows, s.cur = append(s.rows, string(s.cur)), nil
			}
			s.cur = append(s.cur, r)
		}
	}
	return len(p), nil
}

// overwrite drops the old line: every redraw erases to the end of the line.
func (s *screen) overwrite(rest string) string {
	line, _, _ := strings.Cut(rest, "\n")
	if !strings.Contains(line, ansiErase) {
		s.t.Errorf("a redraw leaves the old line's tail: %q", rest)
	}
	s.cur = nil
	return rest
}

func (s *screen) String() string { return strings.Join(append(s.rows, string(s.cur)), "\n") }

// testLive is a live line on a screen, moved by hand: no ticker, a clock
// the test turns.
type testLive struct {
	*Live
	screen *screen
	clock  time.Time
}

func newTestLive(t *testing.T, style Style, width int) *testLive {
	tl := &testLive{screen: &screen{t: t, width: width}, clock: time.Unix(0, 0)}
	style.Unicode = true
	tl.Live = NewLive(tl.screen, style, scanPhases, func() time.Time { return tl.clock }, nil)
	return tl
}

func (tl *testLive) tick(n int) {
	for range n {
		tl.clock = tl.clock.Add(frameEvery)
		tl.frame()
	}
}

// Protection (#809): messages print whole, above one trail line that comes
// back under them; every way a run ends leaves whole lines and the cursor
// at the start of an empty one.
func TestLiveLineScreen(t *testing.T) {
	narrow := Style{Width: 80}
	tests := []struct {
		name string
		run  func(tl *testLive)
		want string
	}{
		{"message above the trail", func(tl *testLive) {
			tl.tick(1)
			tl.clock = tl.clock.Add(minRedraw)
			fmt.Fprintln(tl, "creep scan: warning: a file was not read")
		}, "creep scan: warning: a file was not read\nwalk ●●······   0 requests · 0s\n"},
		{"message right after a redraw waits for the next", func(tl *testLive) {
			tl.tick(1)
			tl.clock = tl.clock.Add(time.Millisecond)
			fmt.Fprintln(tl, "one")
			fmt.Fprintln(tl, "two")
			tl.tick(1)
		}, "one\ntwo\nwalk ●●······   0 requests · 0s\n"},
		{"killed between frames", func(tl *testLive) { tl.tick(5) }, "walk ━━●●····   0 requests · 0s\n"},
		{"done", func(tl *testLive) {
			tl.tick(2)
			tl.Enter(phaseReport)
			tl.Done(false)
			fmt.Fprintln(tl, "gate: pr mode")
		}, "report ●●   done · 0s\ngate: pr mode\n"},
		{"incomplete without a stop", func(tl *testLive) {
			tl.Enter(phaseReport)
			tl.Done(true)
		}, "report ●●   done, but incomplete · 0s\n"},
		{"deadline, then the report", func(tl *testLive) {
			tl.Enter(phaseDiscover)
			tl.tick(1)
			tl.StopAt("budget ran out")
			tl.Enter(phaseRead)
			tl.Enter(phaseReport)
			tl.Done(true)
		}, "discover ××······   stopped: budget ran out · 0s\n"},
		{"error", func(tl *testLive) {
			tl.tick(1)
			tl.Failed(exitcode.ModelOrSandbox)
			tl.Failed(exitcode.ConfigError)
			tl.Close()
			fmt.Fprintln(tl, "creep scan: secret/path.py: boom")
		}, "walk ××······   stopped: model or sandbox error · 0s\ncreep scan: secret/path.py: boom\n"},
		{"closed with no end", func(tl *testLive) {
			tl.tick(1)
			tl.Close()
			tl.tick(3)
		}, ""},
		{"text that does not end its line", func(tl *testLive) {
			tl.tick(1)
			fmt.Fprint(tl, "half")
			tl.tick(5)
			fmt.Fprint(tl, " a line\n")
			tl.tick(1)
		}, "half a line\nwalk ━━●●····   0 requests · 0s\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tl := newTestLive(t, narrow, 80)
			tl.Enter(phaseWalk)
			tt.run(tl)
			got := regexp.MustCompile(`walk [━·●]{8}`).ReplaceAllString(tl.screen.String(), "walk EYES")
			want := regexp.MustCompile(`walk [━·●]{8}`).ReplaceAllString(tt.want, "walk EYES")
			if got != want {
				t.Errorf("screen\n%s\nwant\n%s", tl.screen, tt.want)
			}
		})
	}
}

// Protection (#809): nothing is written while the consent prompt is open,
// and the trail comes back after the answer.
func TestLiveLinePrompt(t *testing.T) {
	tl := newTestLive(t, Style{Width: 80}, 80)
	tl.Enter(phaseCalibrate)
	tl.tick(3)
	ask := HoldPrompt(tl.Live, func(string) (bool, error) {
		fmt.Fprint(tl, "Allow this endpoint? [y/N] ")
		before := tl.screen.writes
		tl.Enter(phaseDiscover)
		tl.tick(50)
		if tl.screen.writes != before || tl.screen.String() != "Allow this endpoint? [y/N] " {
			t.Errorf("%d writes while the prompt is open:\n%s", tl.screen.writes-before, tl.screen)
		}
		return true, nil
	})
	if ok, err := ask("https://h"); !ok || err != nil {
		t.Fatalf("answer %v, %v", ok, err)
	}
	_, _ = tl.screen.Write([]byte("\n")) // the terminal's echo of Enter
	tl.tick(10)
	if got := tl.screen.String(); !strings.HasPrefix(got, "Allow this endpoint? [y/N] \ndiscover ") {
		t.Errorf("after the answer:\n%s", got)
	}
	declined := newTestLive(t, Style{Width: 80}, 80)
	declined.Enter(phaseCalibrate)
	declined.tick(1)
	if ok, _ := HoldPrompt(declined.Live, func(string) (bool, error) { return false, nil })("x"); ok {
		t.Error("a no became a yes")
	}
	declined.Failed(exitcode.ConfigError)
	if got := declined.screen.String(); got != "" {
		t.Errorf("a trail after the prompt was declined:\n%s", got)
	}
	plain := func(string) (bool, error) { return true, nil }
	if ok, _ := HoldPrompt(io.Discard, plain)("x"); !ok {
		t.Error("a writer that is no live line changes the prompt")
	}
	if HoldPrompt(declined.Live, nil) != nil {
		t.Error("no prompt became one")
	}
}

// One write per frame, at most 10 redraws in any second however often a
// frame is asked for, and none for a line that did not change.
func TestLiveLineRedraws(t *testing.T) {
	tl := newTestLive(t, Style{Width: 80}, 80)
	tl.Enter(phaseWalk)
	for range 5000 { // 5 s of frames every millisecond, messages among them
		tl.clock = tl.clock.Add(time.Millisecond)
		before := tl.screen.writes
		tl.Sent(int(tl.clock.UnixMilli())) // a line that always changes
		tl.frame()
		if n := tl.screen.writes - before; n > 1 {
			t.Fatalf("%d writes in one frame", n)
		}
	}
	if tl.screen.writes > 50 {
		t.Errorf("%d redraws in 5 s, want at most 50", tl.screen.writes)
	}
	still := newTestLive(t, Style{Width: 80}, 80)
	still.Enter(phaseReport)
	still.tick(5) // under a second: the same report line each time
	if still.screen.writes != 1 {
		t.Errorf("%d writes of an unchanged line, want 1", still.screen.writes)
	}
}

// The width is asked per redraw, so the trail takes the form that fits a
// window resized during the scan, the last line included.
func TestLiveLineFollowsResize(t *testing.T) {
	width := 120
	tl := newTestLive(t, Style{Width: width}, 200)
	tl.width = func() int { return width }
	tl.Enter(phaseDiscover)
	for _, step := range []struct {
		width int
		whole bool
	}{{120, true}, {60, false}, {100, true}} {
		width = step.width
		tl.tick(1)
		if got := strings.HasPrefix(tl.screen.rows[0], "walk "); got != step.whole {
			t.Errorf("at %d columns: %q", step.width, tl.screen.rows[0])
		}
	}
	width = 60
	tl.Enter(phaseReport)
	tl.Done(false)
	if got := tl.screen.rows[0]; !strings.HasPrefix(got, "report ") {
		t.Errorf("last line at 60 columns: %q", got)
	}
}

// A terminal narrower than creep believes cuts the line, never wraps it.
func TestLiveLineNeverWraps(t *testing.T) {
	for _, width := range []int{5, 20, 40, 79} {
		tl := newTestLive(t, Style{Width: 120}, width)
		for _, phase := range scanPhases.Names {
			tl.Enter(phase)
			tl.tick(10)
			if n := len(tl.screen.rows); n != 1 {
				t.Fatalf("width %d: %d rows:\n%s", width, n, tl.screen)
			}
		}
	}
}

// stalledWriter blocks every write until released.
type stalledWriter struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (w *stalledWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.entered) })
	<-w.release
	return len(p), nil
}

// Protection (#809): with the terminal stalled in the middle of a redraw,
// the scan's goroutines still tell the line where they are; the test would
// hang otherwise.
func TestStalledTerminalNeverHoldsTheState(t *testing.T) {
	w := &stalledWriter{entered: make(chan struct{}), release: make(chan struct{})}
	l := NewLive(w, Style{Width: 80}, scanPhases, nil, nil)
	l.Enter(phaseWalk)
	ticks := make(chan time.Time)
	l.follow(ticks, func() {})
	ticks <- time.Time{}
	<-w.entered
	for i, phase := range []string{phaseCalibrate, phaseDiscover, phaseRead} {
		l.Enter(phase)
		l.Plan(3)
		l.Sent(i + 1)
		l.Answered()
	}
	if s := l.snapshot(); s.phase != 3 || s.sent != 3 || s.asked != 3 || s.planned != 3 {
		t.Errorf("state %+v, want phase 3 with 3 sent, asked and planned", s)
	}
	close(w.release)
	l.Close()
}

// Every method of a nil live line, what a scan without a terminal has, does
// nothing.
func TestNilLiveLine(t *testing.T) {
	var l *Live
	l.Enter(phaseRead)
	l.Sent(1)
	l.Plan(1)
	l.Answered()
	l.StopAt("x")
	l.Failed(3)
	l.Done(true)
	l.Close()
}

// Messages keep their words; only creep's own label is styled.
func TestEmphasize(t *testing.T) {
	bold := "\x1b[1m"
	tests := []struct{ in, plain, colored string }{
		{"creep scan: warning: x\n", "creep scan: " + bold + "warning" + reset + ": x\n", "creep scan: " + bold + "warning" + reset + ": x\n"},
		{"creep scan: error: x\n", "creep scan: error: x\n", "creep scan: " + red + "error" + reset + ": x\n"},
		{"creep scan: a: warning: x\n", "creep scan: a: warning: x\n", "creep scan: a: warning: x\n"},
		{"src/warning: x\n", "src/warning: x\n", "src/warning: x\n"},
	}
	for _, tt := range tests {
		if got := string(emphasize([]byte(tt.in), false)); got != tt.plain {
			t.Errorf("%q, want %q", got, tt.plain)
		}
		got := string(emphasize([]byte(tt.in), true))
		if got != tt.colored || stripColor(got) != tt.in {
			t.Errorf("%q, want %q", got, tt.colored)
		}
	}
}

// BenchmarkLiveFrame is the cost of one frame of a line that changes. At
// most 9.1 are drawn a second, so under 1 ms each is under 1 % of a CPU.
func BenchmarkLiveFrame(b *testing.B) {
	clock := time.Unix(0, 0)
	l := NewLive(&bytes.Buffer{}, Style{Color: true, Unicode: true, Width: 120}, scanPhases, func() time.Time { return clock }, nil)
	l.out = io.Discard
	l.Enter(phaseDiscover)
	n := 0
	b.ReportAllocs()
	for b.Loop() {
		n++
		clock = clock.Add(frameEvery)
		l.Sent(n)
		l.frame()
	}
}
