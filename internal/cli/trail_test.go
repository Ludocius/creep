package cli

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/config"
)

var scanPhases = []string{phaseWalk, phaseCalibrate, phaseDiscover, phaseRead, phaseReport}

func at(phase int, change func(*trailState)) trailState {
	s := trailState{phase: phase, entered: map[int]bool{}}
	for i := range phase + 1 {
		s.entered[i] = true
	}
	if change != nil {
		change(&s)
	}
	return s
}

// playTrail draws n frames, one per frameEvery, of the states next returns.
func playTrail(tr *trail, n int, next func(i int) trailState) []string {
	lines := make([]string, n)
	for i := range n {
		lines[i] = tr.frame(tr.began.Add(time.Duration(i)*frameEvery), next(i))
	}
	return lines
}

// TestTrailLooks: the trail's forms: wide, narrow, ASCII, colored, and how
// a run ends.
func TestTrailLooks(t *testing.T) {
	wide := termStyle{unicode: true, width: 120}
	tests := []struct {
		name  string
		style termStyle
		after time.Duration
		state trailState
		want  string
	}{
		{"running", wide, 38 * time.Second, at(2, func(s *trailState) { s.sent = 4 }),
			"walk ━━━ calibrate ━━━ discover ●●······ read ··· report   4 requests · 38s"},
		{"known total", wide, 70 * time.Second, at(3, func(s *trailState) { s.planned, s.asked = 18, 12 }),
			"walk ━━━ calibrate ━━━ discover ━━━ read ●●······ report   12 of 18 questions · 1m10s"},
		{"report", wide, time.Second, at(4, func(s *trailState) { s.sent = 1 }),
			"walk ━━━ calibrate ━━━ discover ━━━ read ━━━ report ●●   1 request · 1s"},
		{"done", wide, 134 * time.Second, at(4, func(s *trailState) { s.end = "done" }),
			"walk ━━━ calibrate ━━━ discover ━━━ read ━━━ report ●●   done · 2m14s"},
		{"stopped", wide, 598 * time.Second, at(3, func(s *trailState) { s.end, s.stopped = stopWords("budget"), true }),
			"walk ━━━ calibrate ━━━ discover ━━━ read ××······ report   stopped: budget ran out · 9m58s"},
		{"narrow running", termStyle{unicode: true, width: 80}, time.Second, at(2, nil), "discover ●●······   0 requests · 1s"},
		{"narrow done", termStyle{unicode: true, width: 80}, time.Second, at(4, func(s *trailState) { s.end = "done" }), "report ●●   done · 1s"},
		{"tiny keeps the counts", termStyle{unicode: true, width: 20}, time.Second, at(2, nil), "0 requests · 1s"},
		{"ASCII", termStyle{width: 120}, time.Second, at(2, nil), "walk === calibrate === discover oo...... read ... report   0 requests - 1s"},
		{"colored", termStyle{unicode: true, color: true, width: 80}, time.Second, at(0, nil),
			"walk " + green + "●●" + reset + dim + "······" + reset + "   0 requests · 1s"},
		{"no phase yet", wide, time.Second, at(-1, nil), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tr := newTrail(scanPhases, tt.style, time.Time{})
			tr.blinked = tr.began.Add(tt.after) // eyes open
			if got := tr.frame(tr.began.Add(tt.after), tt.state); got != tt.want {
				t.Errorf("line\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// The trail has the phases this run has, and never draws one done that did
// not run.
func TestTrailPhasesAreTheRuns(t *testing.T) {
	var cfg config.Config
	cfg.Scanners.Enabled, cfg.Sandbox.Enabled = []string{"gitleaks"}, true
	tests := []struct {
		name    string
		cfg     config.Config
		nightly bool
		want    []string
	}{
		{"plain", config.Config{}, true, scanPhases},
		{"pr: the sandbox does not run", cfg, false, []string{phaseWalk, phaseCalibrate, phaseDiscover, phaseRead, phaseScanners, phaseReport}},
		{"nightly", cfg, true, []string{phaseWalk, phaseCalibrate, phaseDiscover, phaseRead, phaseScanners, phaseVerify, phaseReport}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := trailPhases(tt.cfg, tt.nightly); !slices.Equal(got, tt.want) {
				t.Errorf("phases %v, want %v", got, tt.want)
			}
		})
	}
	tr := newTrail(scanPhases, termStyle{unicode: true, width: 120}, time.Time{})
	s := at(4, func(s *trailState) { s.end = "done"; delete(s.entered, 1) })
	if got := tr.frame(tr.began, s); !strings.HasPrefix(got, "walk ━━━ calibrate ··· discover ━━━ ") {
		t.Errorf("a phase that did not run is drawn done: %s", got)
	}
}

// Motion: with a known total the eyes never move back, outside a run-out
// they move at most one cell a frame, and pacing draws no trail.
func TestTrailMotion(t *testing.T) {
	style := termStyle{unicode: true, width: 120}
	t.Run("known total", func(t *testing.T) {
		tr := newTrail(scanPhases, style, time.Time{})
		prev := 0
		playTrail(tr, 60, func(i int) trailState {
			if i > 0 && (tr.pos < prev || tr.pos > prev+1) {
				t.Fatalf("frame %d: eyes went from %d to %d", i, prev, tr.pos)
			}
			prev = tr.pos
			return at(3, func(s *trailState) { s.planned, s.asked = 18, min(i/2*3, 18) })
		})
		if tr.pos != lastCell {
			t.Errorf("eyes at %d with every question asked, want %d", tr.pos, lastCell)
		}
	})
	t.Run("pacing", func(t *testing.T) {
		tr := newTrail(scanPhases, style, time.Time{})
		prev, seen := 0, map[int]bool{}
		lines := playTrail(tr, 80, func(int) trailState {
			if d := tr.pos - prev; d < -1 || d > 1 {
				t.Fatalf("eyes went from %d to %d", prev, tr.pos)
			}
			prev, seen[tr.pos] = tr.pos, true
			return at(1, nil)
		})
		if len(seen) != lastCell+1 {
			t.Errorf("eyes reached cells %v, want all %d", seen, lastCell+1)
		}
		for _, l := range lines {
			if strings.Count(l, "━") != idleGap {
				t.Fatalf("a trail in a gap with no known total: %s", l)
			}
		}
	})
	t.Run("blink", func(t *testing.T) {
		tr := newTrail(scanPhases, style, time.Time{})
		shut := 0
		for _, l := range playTrail(tr, int(9*time.Second/frameEvery), func(int) trailState { return at(1, nil) }) {
			if strings.Contains(l, "──") {
				shut++
			}
		}
		if shut != 2 {
			t.Errorf("%d blinks in 9 s, want 2 (one frame every 3 s)", shut)
		}
	})
}

// Run-out: when a phase ends the eyes finish the gap within runOutMax of
// display time, two cells a frame; a phase that is over by then, or the end
// of the run, skips it.
func TestTrailRunOut(t *testing.T) {
	newAt := func(phase int) *trail {
		tr := newTrail(scanPhases, termStyle{unicode: true, width: 120}, time.Time{})
		tr.frame(tr.began, at(phase, nil))
		return tr
	}
	t.Run("runs out", func(t *testing.T) {
		tr, prev := newAt(1), 0
		for i := 1; tr.phase == 1; i++ {
			tr.frame(tr.began.Add(time.Duration(i)*frameEvery), at(2, nil))
			if lag := time.Duration(i-1) * frameEvery; lag > runOutMax+frameEvery {
				t.Fatalf("still on the old phase after %v", lag)
			}
			if tr.phase == 1 && tr.pos-prev > runOutStep {
				t.Fatalf("eyes jumped from %d to %d", prev, tr.pos)
			}
			prev = tr.pos
		}
	})
	t.Run("slow frames give up", func(t *testing.T) {
		tr := newAt(1)
		tr.frame(tr.began.Add(time.Second), at(2, nil))
		tr.frame(tr.began.Add(time.Second+runOutMax), at(2, nil))
		if tr.phase != 2 {
			t.Error("the run-out outlived its limit")
		}
	})
	t.Run("next phase over too", func(t *testing.T) {
		tr := newAt(0)
		tr.frame(tr.began.Add(frameEvery), at(1, nil))
		tr.frame(tr.began.Add(2*frameEvery), at(2, nil))
		if tr.phase != 2 {
			t.Errorf("display on phase %d, want 2 at once", tr.phase)
		}
	})
	t.Run("end of the run", func(t *testing.T) {
		tr := newAt(3)
		if l := tr.frame(tr.began.Add(frameEvery), at(4, func(s *trailState) { s.end = "done" })); !strings.Contains(l, "report ●●   done") {
			t.Errorf("the end waits for a frame: %s", l)
		}
	})
}

func TestElapsed(t *testing.T) {
	for d, want := range map[time.Duration]string{-time.Second: "0s", 999 * time.Millisecond: "0s", 59 * time.Second: "59s", 62 * time.Second: "1m02s", 3605 * time.Second: "1h00m05s"} {
		if got := elapsed(d); got != want {
			t.Errorf("elapsed(%v) = %s, want %s", d, got, want)
		}
	}
}
