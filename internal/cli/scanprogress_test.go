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

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/scanrun"
)

// progressLine is every line phase progress may print: the command, a phase
// ID and counts, nothing else (threat model R13).
var progressLine = regexp.MustCompile(`^creep scan: (walk|calibrate|discover|plan|read|scanners|verify|report)(, \d+ requests sent(, \d+ in flight)?(, \d+ hypotheses planned)?)?$`)

// steppingClock advances by step on every read.
func steppingClock(step time.Duration) func() time.Time {
	var clock time.Time
	return func() time.Time { clock = clock.Add(step); return clock }
}

// progressRecorder writes what phaseProgress builds, as runStats.emit does.
type progressRecorder struct {
	p   *phaseProgress
	out *bytes.Buffer
}

func (r progressRecorder) enter(phase string, sent int) { r.out.WriteString(r.p.enter(phase, sent)) }
func (r progressRecorder) sent(total int)               { r.out.WriteString(r.p.sent(total, 0)) }
func (r progressRecorder) plan(hypotheses int)          { r.p.plan(hypotheses) }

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
		run   func(p progressRecorder)
		wantN int
		want  []string // expected lines, in order; nil checks only the count
	}{
		{"phase change prints its line at once", time.Millisecond, func(p progressRecorder) {
			p.enter(phaseCalibrate, 0)
			p.enter(phaseDiscover, 3)
		}, 2, []string{"creep scan: calibrate", "creep scan: discover"}},
		{"quick requests print no count", progressEvery / 10, func(p progressRecorder) {
			p.enter(phaseDiscover, 0)
			for i := 1; i <= 5; i++ {
				p.sent(i)
			}
		}, 1, []string{"creep scan: discover"}},
		{"slow requests print the phase's own count", progressEvery, func(p progressRecorder) {
			p.enter(phaseDiscover, 7)
			p.sent(8)
			p.sent(9)
		}, 3, []string{"creep scan: discover", "creep scan: discover, 1 requests sent", "creep scan: discover, 2 requests sent"}},
		{"throttled to every other request", progressEvery / 2, func(p progressRecorder) {
			p.enter(phaseDiscover, 0)
			for i := 1; i <= 4; i++ {
				p.sent(i)
			}
		}, 3, []string{"creep scan: discover", "creep scan: discover, 2 requests sent", "creep scan: discover, 4 requests sent"}},
		{"read line carries the plan", progressEvery, func(p progressRecorder) {
			p.enter(phaseRead, 2)
			p.plan(40)
			p.sent(3)
		}, 2, []string{"creep scan: read", "creep scan: read, 1 requests sent, 40 hypotheses planned"}},
		{"plan does not outlive its phase", progressEvery, func(p progressRecorder) {
			p.enter(phaseRead, 0)
			p.plan(40)
			p.enter(phaseScanners, 0)
			p.sent(1)
		}, 3, []string{"creep scan: read", "creep scan: scanners", "creep scan: scanners, 1 requests sent"}},
		{"negative plan prints no plan", progressEvery, func(p progressRecorder) {
			p.enter(phaseRead, 0)
			p.plan(-1)
			p.sent(1)
		}, 2, []string{"creep scan: read", "creep scan: read, 1 requests sent"}},
		{"no count before the first phase", progressEvery, func(p progressRecorder) {
			p.sent(1)
		}, 0, nil},
		{"run cut mid-read leaves whole lines", progressEvery, func(p progressRecorder) {
			p.enter(phaseRead, 0)
			p.plan(1000)
			p.sent(1)
		}, 2, []string{"creep scan: read", "creep scan: read, 1 requests sent, 1000 hypotheses planned"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			tt.run(progressRecorder{startPhaseProgress(&out, "creep scan", steppingClock(tt.step)), &out})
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
	none.sent(1, 0)
	none.tick(time.Time{}, 1, 1)
	var noStats *runStats
	noStats.enter(phaseVerify)
	noStats.planRead(3)
}

// TestPhaseProgressPrintsNoRepositoryText drives progress through the
// stats wrappers every model call passes, with a path, a class and a
// secret-like name planted in what the calls carry: the terminal gets
// phase IDs and counts only.
func TestPhaseProgressPrintsNoRepositoryText(t *testing.T) {
	// The key-like value is built at run time so secret scanners do not
	// flag the test source.
	planted := []string{"src/secret_key.py", "AKIA" + "ABCDEFGHIJKLMNOP", "UserController", "../../etc/passwd", "\x1b[31m"}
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

// TestPhaseProgressBetweenPhases: a request sent after a phase's timer
// stopped and before the next began, such as the tool canary's after the
// walk, is counted in no phase's line.
func TestPhaseProgressBetweenPhases(t *testing.T) {
	tests := []struct {
		name  string
		phase bool // a phase is running when the request is sent
		want  []string
	}{
		{"between phases: no count", false, []string{"creep scan: walk"}},
		{"inside a phase: its count", true, []string{"creep scan: walk", "creep scan: calibrate", "creep scan: calibrate, 1 requests sent"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			st := newRunStats(nil)
			st.progress = startPhaseProgress(&out, "creep scan", steppingClock(progressEvery))
			send := st.countRequests(st.countSent(func(context.Context, gateway.Call) (*gateway.Reply, error) {
				return &gateway.Reply{Status: 200}, nil
			}))
			st.start(phaseWalk)()
			if tt.phase {
				defer st.start(phaseCalibrate)()
			}
			_, _ = send(context.Background(), gateway.Call{Purpose: "canary"})
			assertLines(t, checkProgressOutput(t, out.String()), tt.want)
		})
	}
}

// TestPhaseLinesForScannersAndVerify: the scanners and verify phases print
// their line only when they run: scanners when any is enabled, verify when
// the sandbox is enabled in a nightly scan.
func TestPhaseLinesForScannersAndVerify(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no scanner is found, so none runs
	nightly := runGate{mode: config.ModeChoice{Mode: config.ModeNightly}}
	tests := []struct {
		name     string
		scanners []string
		sandbox  bool
		gate     runGate
		want     []string
	}{
		{"nothing enabled", nil, false, nightly, nil},
		{"scanners enabled", []string{"osv-scanner"}, false, nightly, []string{"creep scan: scanners"}},
		{"sandbox in a nightly scan", nil, true, nightly, []string{"creep scan: verify"}},
		{"sandbox in a pr scan", nil, true, runGate{}, nil},
		{"both", []string{"gitleaks"}, true, nightly, []string{"creep scan: scanners", "creep scan: verify"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			s := &session{stats: newRunStats(nil), gate: tt.gate}
			s.stats.progress = startPhaseProgress(&out, "creep scan", nil)
			s.cfg.Scanners.Enabled = tt.scanners
			s.cfg.Sandbox.Enabled = tt.sandbox
			s.deps.runScanner = func(context.Context, scanrun.Job) scanrun.Result {
				t.Error("a scanner ran with none on PATH")
				return scanrun.Result{}
			}
			s.runScanners(context.Background(), io.Discard)
			s.verifyApp(context.Background(), io.Discard, repoFiles{}, time.Now().Add(time.Hour), pocInput{})
			assertLines(t, checkProgressOutput(t, out.String()), tt.want)
		})
	}
}

func assertLines(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("lines\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestPhaseProgressOnlyOnTerminal:a pipe, a file or a buffer gets no phase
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
