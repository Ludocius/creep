package cli

import (
	"bytes"
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/Ludocius/creep/internal/config"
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
