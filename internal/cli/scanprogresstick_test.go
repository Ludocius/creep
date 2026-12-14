package cli

import (
	"bytes"
	"context"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/gateway"
)

// fakeClock is a clock the test moves; safe to read from the ticker.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// slowSend is a transport whose calls block until release closes, carrying
// repository-like text that must never reach the terminal.
type slowSend struct {
	started chan struct{}
	release chan struct{}
}

func newSlowSend() *slowSend {
	return &slowSend{started: make(chan struct{}, 8), release: make(chan struct{})}
}

func (s *slowSend) send(ctx context.Context, _ gateway.Call) (*gateway.Reply, error) {
	s.started <- struct{}{}
	select {
	case <-s.release:
		return &gateway.Reply{Status: 200, Body: []byte("src/secret_key.py UserController")}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// TestPhaseProgressInFlight: while a single slow request is out, a tick
// past progressEvery prints the phase's counts with the request in flight;
// a tick inside the throttle, with nothing in flight or between phases
// prints nothing; every line is phase and counts only (threat model R13).
func TestPhaseProgressInFlight(t *testing.T) {
	// Built at run time so secret scanners do not flag the test source.
	planted := []string{"src/secret_key.py", "AKIA" + "ABCDEFGHIJKLMNOP", "UserController", "\x1b[31m"}
	tests := []struct {
		name     string
		phase    string // "" sends between phases
		plan     int
		requests int             // slow requests in flight during the ticks
		ticks    []time.Duration // clock advance before each tick
		release  bool            // the requests return before the run ends
		want     []string
	}{
		{"slow read request shows in flight", phaseRead, 40, 1, []time.Duration{progressEvery},
			false, []string{"creep scan: read", "creep scan: read, 0 requests sent, 1 in flight, 40 hypotheses planned"}},
		{"bounded: one line per progressEvery", phaseDiscover, 0, 1,
			[]time.Duration{progressEvery, progressEvery / 2, progressEvery / 2, progressEvery}, false,
			[]string{"creep scan: discover", "creep scan: discover, 0 requests sent, 1 in flight",
				"creep scan: discover, 0 requests sent, 1 in flight", "creep scan: discover, 0 requests sent, 1 in flight"}},
		{"inside the throttle: nothing", phaseRead, 0, 1, []time.Duration{progressEvery / 2}, false, []string{"creep scan: read"}},
		{"nothing in flight: nothing", phaseRead, 3, 0, []time.Duration{progressEvery, progressEvery}, false, []string{"creep scan: read"}},
		{"between phases: nothing", "", 0, 1, []time.Duration{progressEvery}, false, nil},
		{"two in flight", phaseCalibrate, 0, 2, []time.Duration{progressEvery}, false,
			[]string{"creep scan: calibrate", "creep scan: calibrate, 0 requests sent, 2 in flight"}},
		{"returned request is no longer in flight", phaseRead, 0, 1, []time.Duration{progressEvery}, true,
			[]string{"creep scan: read", "creep scan: read, 0 requests sent, 1 in flight", "creep scan: read, 1 requests sent"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			clock := &fakeClock{}
			st := newRunStats(clock.now)
			st.progress = startPhaseProgress(&out, "creep scan", clock.now)
			ticks := make(chan time.Time)
			stop, _ := st.watchTicks(context.Background(), ticks)
			if tt.phase != "" {
				defer st.start(tt.phase)()
				st.planRead(tt.plan)
			}
			slow := newSlowSend()
			send := st.countRequests(st.countSent(slow.send))
			var wg sync.WaitGroup
			for range tt.requests {
				wg.Go(func() {
					_, _ = send(context.Background(), gateway.Call{Purpose: planted[0], Payload: []byte(strings.Join(planted, " "))})
				})
				<-slow.started
			}
			for _, d := range tt.ticks {
				clock.advance(d)
				ticks <- clock.now()
			}
			// Taken only once the last tick's line is out, so stop cannot
			// drop it; at the same time it prints nothing (the throttle).
			ticks <- clock.now()
			if tt.release {
				clock.advance(progressEvery)
				close(slow.release)
				wg.Wait()
			}
			stop() // waits for the last tick's line
			if !tt.release {
				close(slow.release)
				wg.Wait()
			}
			assertLines(t, checkProgressOutput(t, out.String()), tt.want)
			for _, p := range planted {
				if strings.Contains(out.String(), p) {
					t.Errorf("progress prints planted %q:\n%s", p, out.String())
				}
			}
		})
	}
}

// TestWatchTicksStops: the ticker ends with stop, a canceled scan context
// or the scan deadline, takes no tick after it ends and leaves whole lines
// only; with no terminal (nil progress) nothing starts.
func TestWatchTicksStops(t *testing.T) {
	tests := []struct {
		name string
		end  func(ctx *deadlineCtx, cancel context.CancelFunc, stop func())
	}{
		{"stop at run end", func(_ *deadlineCtx, _ context.CancelFunc, stop func()) { stop() }},
		{"scan context canceled", func(_ *deadlineCtx, cancel context.CancelFunc, _ func()) { cancel() }},
		{"scan deadline", func(ctx *deadlineCtx, _ context.CancelFunc, _ func()) { ctx.expire() }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			clock := &fakeClock{}
			st := newRunStats(clock.now)
			st.progress = startPhaseProgress(&out, "creep scan", clock.now)
			parent, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx := newDeadlineCtx(parent)
			ticks := make(chan time.Time)
			stop, done := st.watchTicks(ctx, ticks)
			st.enter(phaseRead)
			st.begin()
			clock.advance(progressEvery)
			ticks <- clock.now()
			ticks <- clock.now() // taken only once the first tick's line is out
			tt.end(ctx, cancel, stop)
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("the ticker goroutine did not end")
			}
			select {
			case ticks <- clock.now():
				t.Fatal("the ticker took a tick after it ended")
			case <-time.After(20 * time.Millisecond):
			}
			stop() // safe to call again
			lines := checkProgressOutput(t, out.String())
			assertLines(t, lines, []string{"creep scan: read", "creep scan: read, 0 requests sent, 1 in flight"})
		})
	}
	var none *runStats
	none.watchProgress(context.Background())()
	newRunStats(nil).watchProgress(context.Background())()
}

// deadlineCtx is a scan context whose deadline the test passes by hand.
type deadlineCtx struct {
	context.Context
	once sync.Once
	done chan struct{}
}

func newDeadlineCtx(parent context.Context) *deadlineCtx {
	c := &deadlineCtx{Context: parent, done: make(chan struct{})}
	context.AfterFunc(parent, c.expire)
	return c
}

func (c *deadlineCtx) expire() { c.once.Do(func() { close(c.done) }) }

func (c *deadlineCtx) Done() <-chan struct{} { return c.done }

func (c *deadlineCtx) Err() error {
	select {
	case <-c.done:
		if err := c.Context.Err(); err != nil {
			return err
		}
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// blockingWriter is a stalled terminal: Write blocks until release closes.
type blockingWriter struct {
	writing chan struct{}
	release chan struct{}
}

func (w *blockingWriter) Write(b []byte) (int, error) {
	w.writing <- struct{}{}
	<-w.release
	return len(b), nil
}

// TestStalledTerminalFreesStats: a progress line stuck on a stalled
// terminal holds no stats lock, so the stats still count and print.
func TestStalledTerminalFreesStats(t *testing.T) {
	w := &blockingWriter{writing: make(chan struct{}, 1), release: make(chan struct{})}
	st := newRunStats(nil)
	st.progress = startPhaseProgress(w, "creep scan", nil)
	entered := make(chan struct{})
	go func() {
		defer close(entered)
		st.enter(phaseRead)
	}()
	<-w.writing
	counted := make(chan struct{})
	go func() {
		defer close(counted)
		st.addRequest(gateway.Call{Purpose: "reader"}, &gateway.Reply{Status: 200}, nil, false)
		st.setReadNote("")
		st.print(io.Discard, pricing{})
	}()
	select {
	case <-counted:
	case <-time.After(10 * time.Second):
		t.Fatal("a stalled terminal holds the stats lock")
	}
	close(w.release)
	<-entered
}

// TestInFlightCadence: with ticks every tickEvery that land a hair early or
// on time, as a real ticker's do, a slow request still gets a line at
// least every one and a half seconds, never every other second.
func TestInFlightCadence(t *testing.T) {
	tests := []struct {
		name   string
		jitter func(i int) time.Duration
	}{
		{"on time", func(int) time.Duration { return 0 }},
		{"every tick early", func(int) time.Duration { return -time.Nanosecond }},
		{"every other tick early", func(i int) time.Duration { return -time.Duration(i%2) * time.Nanosecond }},
		{"every tick late", func(int) time.Duration { return time.Millisecond }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var start time.Time
			p := startPhaseProgress(io.Discard, "creep scan", func() time.Time { return start })
			p.enter(phaseRead, 0)
			last, bound := start, progressEvery+progressEvery/2
			for i := 1; i <= 40; i++ {
				at := start.Add(time.Duration(i)*tickEvery + tt.jitter(i))
				if p.tick(at, 0, 1) == "" {
					continue
				}
				if gap := at.Sub(last); gap > bound {
					t.Fatalf("tick %d: a line after %s, want at most %s", i, gap, bound)
				}
				last = at
			}
		})
	}
}

// TestStopWaitsForWrite: stop does not return while the ticker is writing
// a line, so nothing reaches the terminal after the run ends.
func TestStopWaitsForWrite(t *testing.T) {
	w := &blockingWriter{writing: make(chan struct{}, 1), release: make(chan struct{})}
	st := newRunStats(nil)
	var start time.Time
	st.progress = startPhaseProgress(w, "creep scan", func() time.Time { return start })
	st.progress.enter(phaseRead, 0) // built, not written: only the tick writes
	st.begin()
	ticks := make(chan time.Time, 1)
	ticks <- start.Add(progressEvery)
	stop, _ := st.watchTicks(context.Background(), ticks)
	<-w.writing
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		stop()
	}()
	select {
	case <-stopped:
		t.Fatal("stop returned while a line was being written")
	case <-time.After(50 * time.Millisecond):
	}
	close(w.release)
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("stop did not return after the write")
	}
}
