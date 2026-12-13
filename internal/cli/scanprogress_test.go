package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/gateway"
)

// progressLine is every line phase progress may print: the command, a phase
// ID and counts, nothing else (threat model R13).
var progressLine = regexp.MustCompile(`^creep scan: (walk|calibrate|discover|plan|read|scanners|verify|report)(, \d+ requests sent(, \d+ hypotheses planned)?)?$`)

// steppingClock advances by step on every read.
func steppingClock(step time.Duration) func() time.Time {
	var clock time.Time
	return func() time.Time { clock = clock.Add(step); return clock }
}

// checkProgressOutput fails unless out is whole lines of progressLine.
func checkProgressOutput(t *testing.T, out string) []string {
	t.Helper()
	if out == "" {
		return nil
	}
	if !strings.HasSuffix(out, "\n") || strings.ContainsAny(out, "\r\x1b") {
		t.Fatalf("progress leaves a partial or rewritten line: %q", out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	for _, l := range lines {
		if !progressLine.MatchString(l) {
			t.Errorf("line %q is not phase and counts only", l)
		}
	}
	return lines
}

// TestPhaseProgress: one line per phase change, sent counts at most once
// per progressEvery and per phase, the planned hypotheses on the read line,
// and a phase cut short (the deadline, an error) leaves whole lines only.
func TestPhaseProgress(t *testing.T) {
	tests := []struct {
		name  string
		step  time.Duration
		run   func(p *phaseProgress)
		wantN int
		want  []string // expected lines, in order; nil checks only the count
	}{
		{"phase change prints its line at once", time.Millisecond, func(p *phaseProgress) {
			p.enter(phaseCalibrate, 0)
			p.enter(phaseDiscover, 3)
		}, 2, []string{"creep scan: calibrate", "creep scan: discover"}},
		{"quick requests print no count", progressEvery / 10, func(p *phaseProgress) {
			p.enter(phaseDiscover, 0)
			for i := 1; i <= 5; i++ {
				p.sent(i)
			}
		}, 1, []string{"creep scan: discover"}},
		{"slow requests print the phase's own count", progressEvery, func(p *phaseProgress) {
			p.enter(phaseDiscover, 7)
			p.sent(8)
			p.sent(9)
		}, 3, []string{"creep scan: discover", "creep scan: discover, 1 requests sent", "creep scan: discover, 2 requests sent"}},
		{"throttled to every other request", progressEvery / 2, func(p *phaseProgress) {
			p.enter(phaseDiscover, 0)
			for i := 1; i <= 4; i++ {
				p.sent(i)
			}
		}, 3, []string{"creep scan: discover", "creep scan: discover, 2 requests sent", "creep scan: discover, 4 requests sent"}},
		{"read line carries the plan", progressEvery, func(p *phaseProgress) {
			p.enter(phaseRead, 2)
			p.plan(40)
			p.sent(3)
		}, 2, []string{"creep scan: read", "creep scan: read, 1 requests sent, 40 hypotheses planned"}},
		{"plan does not outlive its phase", progressEvery, func(p *phaseProgress) {
			p.enter(phaseRead, 0)
			p.plan(40)
			p.enter(phaseScanners, 0)
			p.sent(1)
		}, 3, []string{"creep scan: read", "creep scan: scanners", "creep scan: scanners, 1 requests sent"}},
		{"negative plan prints no plan", progressEvery, func(p *phaseProgress) {
			p.enter(phaseRead, 0)
			p.plan(-1)
			p.sent(1)
		}, 2, []string{"creep scan: read", "creep scan: read, 1 requests sent"}},
		{"no count before the first phase", progressEvery, func(p *phaseProgress) {
			p.sent(1)
		}, 0, nil},
		{"run cut mid-read leaves whole lines", progressEvery, func(p *phaseProgress) {
			p.enter(phaseRead, 0)
			p.plan(1000)
			p.sent(1)
		}, 2, []string{"creep scan: read", "creep scan: read, 1 requests sent, 1000 hypotheses planned"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			tt.run(startPhaseProgress(&out, "creep scan", steppingClock(tt.step)))
			lines := checkProgressOutput(t, out.String())
			if len(lines) != tt.wantN {
				t.Fatalf("%d lines, want %d:\n%s", len(lines), tt.wantN, out.String())
			}
			for i, w := range tt.want {
				if lines[i] != w {
					t.Errorf("line %d %q, want %q", i, lines[i], w)
				}
			}
		})
	}
	var none *phaseProgress
	none.enter(phaseRead, 0)
	none.plan(3)
	none.sent(1)
	var noStats *runStats
	noStats.enter(phaseVerify)
	noStats.planRead(3)
}

// TestPhaseProgressPrintsNoRepositoryText drives progress through the
// stats wrappers every model call passes, with a path, a class and a
// secret-like name planted in what the calls carry: the terminal gets
// phase IDs and counts only.
func TestPhaseProgressPrintsNoRepositoryText(t *testing.T) {
	planted := []string{"src/secret_key.py", "AKIAABCDEFGHIJKLMNOP", "UserController", "../../etc/passwd", "\x1b[31m"}
	tests := []struct {
		name    string
		purpose string
		payload string
		status  int
		err     error
	}{
		{"path in the purpose", planted[0], "x", 200, nil},
		{"secret-like payload", "reader", planted[1] + " " + planted[2], 200, nil},
		{"escape in a failed reply", planted[4], planted[3], 500, nil},
		{"transport error", planted[3], planted[0], 0, context.DeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			st := newRunStats(steppingClock(progressEvery))
			st.progress = startPhaseProgress(&out, "creep scan", steppingClock(progressEvery))
			send := st.countRequests(st.countSent(func(context.Context, gateway.Call) (*gateway.Reply, error) {
				if tt.err != nil {
					return nil, tt.err
				}
				return &gateway.Reply{Status: tt.status, Body: []byte(tt.payload)}, nil
			}))
			for _, phase := range []string{phaseDiscover, phaseRead} {
				done := st.start(phase)
				st.planRead(2)
				for range 3 {
					_, _ = send(context.Background(), gateway.Call{Purpose: tt.purpose, Payload: []byte(tt.payload)})
				}
				done()
			}
			lines := checkProgressOutput(t, out.String())
			if len(lines) < 4 {
				t.Errorf("%d lines, want the two phases and their counts:\n%s", len(lines), out.String())
			}
			for _, p := range planted {
				if strings.Contains(out.String(), p) {
					t.Errorf("progress prints planted %q:\n%s", p, out.String())
				}
			}
		})
	}
}

// TestPhaseProgressOnlyOnTerminal: a pipe, a file or a buffer gets no phase
// progress, so captured output, CI logs and json or sarif runs are unchanged.
func TestPhaseProgressOnlyOnTerminal(t *testing.T) {
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	for name, stderr := range map[string]io.Writer{"buffer": &bytes.Buffer{}, "file": file, "pipe": w, "nil file": (*os.File)(nil), "discard": io.Discard} {
		t.Run(name, func(t *testing.T) {
			if p := newPhaseProgress(stderr, "creep scan", nil); p != nil {
				t.Errorf("phase progress on a %s", name)
			}
		})
	}
}
