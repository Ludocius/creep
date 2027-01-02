package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/termview"
)

// The trail has the phases this run has.
func TestTrailPhasesAreTheRuns(t *testing.T) {
	var cfg config.Config
	cfg.Scanners.Enabled, cfg.Sandbox.Enabled = []string{"gitleaks"}, true
	tests := []struct {
		name    string
		cfg     config.Config
		nightly bool
		want    []string
	}{
		{"plain", config.Config{}, true, []string{phaseWalk, phaseCalibrate, phaseDiscover, phaseRead, phaseReport}},
		{"pr: the sandbox does not run", cfg, false, []string{phaseWalk, phaseCalibrate, phaseDiscover, phaseRead, phaseScanners, phaseReport}},
		{"nightly", cfg, true, []string{phaseWalk, phaseCalibrate, phaseDiscover, phaseRead, phaseScanners, phaseVerify, phaseReport}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := trailPhases(tt.cfg, tt.nightly)
			if !slices.Equal(got.Names, tt.want) || got.Asking != phaseRead {
				t.Errorf("phases %+v, want %v", got, tt.want)
			}
			if at := trailPhase(phasePlan); at != phaseRead {
				t.Errorf("the trail draws plan at %q, want the start of read", at)
			}
		})
	}
}

// stalledWriter blocks every write until released, then closes drawn once a
// write holds want.
type stalledWriter struct {
	entered, release, drawn chan struct{}
	want                    string
	enter, draw             sync.Once
}

func (w *stalledWriter) Write(p []byte) (int, error) {
	w.enter.Do(func() { close(w.entered) })
	<-w.release
	if bytes.Contains(p, []byte(w.want)) {
		w.draw.Do(func() { close(w.drawn) })
	}
	return len(p), nil
}

// Protection (#809): with the terminal stalled in the middle of a redraw,
// model calls and phase changes go on, and the trail shows them once it
// answers; the test would hang otherwise.
func TestStalledTerminalNeverDelaysModelCalls(t *testing.T) {
	w := &stalledWriter{entered: make(chan struct{}), release: make(chan struct{}), drawn: make(chan struct{}), want: "4 requests"}
	st := newRunStats(nil)
	st.live = termview.NewLive(w, termview.Style{Width: 80}, trailPhases(config.Config{}, false), nil, nil)
	st.live.Enter(phaseWalk)
	st.live.Start()
	<-w.entered
	send := st.countRequests(st.countSent(func(context.Context, gateway.Call) (*gateway.Reply, error) {
		return &gateway.Reply{Status: 200}, nil
	}))
	for _, phase := range []string{phaseCalibrate, phaseDiscover, phasePlan, phaseRead} {
		done := st.start(phase)
		st.planRead(3)
		if _, err := send(context.Background(), gateway.Call{}); err != nil {
			t.Fatal(err)
		}
		st.live.Answered()
		done()
	}
	st.enter(phaseReport) // the read phase counts questions, not requests
	close(w.release)
	<-w.drawn
	st.live.Close()
}

// resizable is a terminal that shows everything and whose columns change.
func resizable(deps scanDeps, columns int64) (scanDeps, *atomic.Int64) {
	width := &atomic.Int64{}
	width.Store(columns)
	deps.terminal = func(io.Writer) termview.Info {
		return termview.Info{TTY: true, ANSI: true, UTF8: true, Width: int(width.Load())}
	}
	return deps, width
}

// Through the production gateway, the trail comes back after the consent
// prompt and follows a window made narrower while it was open: its last line
// is the short form, which starts with the phase it is in. The frames before
// it prove nothing, since the display may lag behind the scan.
func TestScanTrailAfterPromptAndResize(t *testing.T) {
	cfg, _ := commandScan(t, "answer", "")
	t.Setenv(policyEnv, "") // so consent is asked
	for _, kv := range os.Environ() {
		name, value, _ := strings.Cut(kv, "=")
		if config.InCI(func(n string) string { return map[string]string{name: value}[n] }) {
			t.Setenv(name, "") // the gateway never asks in CI
		}
	}
	deps, width := resizable(commandDeps(), 120)
	deps.connect = func(r *config.Resolved, runDir string, stderr io.Writer) (modelLink, error) {
		return connectWithPrompt(r, runDir, stderr, func(string) (bool, error) {
			width.Store(60)
			_, err := io.WriteString(stderr, "[y/N] ")
			return true, err
		})
	}
	code, out, errOut := runScanWith(deps, "scan", "--config", cfg)
	if code != exitcode.OK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	_, after, asked := strings.Cut(stripColor(errOut), "[y/N] ")
	if !asked || !strings.Contains(after, ansiNoWrap+"report ●●   done · ") {
		t.Errorf("the trail after the prompt:\n%q", errOut)
	}
}

// The summary gets the terminal's width and color and the reader's note.
func TestScanSummaryLook(t *testing.T) {
	cfg := scanRepo(t, map[string]string{"app.py": manySinks(40)}, "budget:\n  max_tokens: 200000\n")
	deps, _ := resizable(cutDeps(newCutModel(sqliVulnerable, "", 0), calibrate.TierL), 60)
	_, out, errOut := runScanWith(deps, "scan", "--config", cfg, "--stability", "3")
	plain := stripColor(out)
	if plain == out {
		t.Errorf("no color:\n%s", out)
	}
	if !readNoteLine.MatchString(joinFields(plain)) {
		t.Errorf("no reader note:\n%s\n%s", out, errOut)
	}
	for l := range strings.Lines(plain) {
		if n := len([]rune(strings.TrimSuffix(l, "\n"))); n > 60 {
			t.Errorf("line of %d columns on a terminal of 60: %q", n, l)
		}
	}
}

// The trail draws the plan phase as the start of read.
func TestTrailDrawsPlanAsRead(t *testing.T) {
	var b bytes.Buffer
	st := newRunStats(nil)
	st.live = termview.NewLive(&b, termview.Style{Width: 80}, trailPhases(config.Config{}, false), nil, nil)
	st.enter(phaseDiscover)
	st.enter(phasePlan)
	st.live.StopAt("x")
	st.live.Done(true)
	if !strings.Contains(b.String(), "read xx...... ") {
		t.Errorf("trail %q", b.String())
	}
}
