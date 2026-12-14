package cli

import (
	"context"
	"io"
	"time"
)

// emit runs build under st.mu and writes the line it returns after the
// unlock, so a stalled terminal never holds the stats lock that every
// model call takes (#605). The progress write lock, taken first, keeps
// the lines in the order they were built.
func (st *runStats) emit(build func() string) {
	p := st.progress
	if p != nil {
		p.out.Lock()
		defer p.out.Unlock()
	}
	st.mu.Lock()
	line := build()
	st.mu.Unlock()
	if p != nil && line != "" {
		_, _ = io.WriteString(p.w, line)
	}
}

// tickEvery is the in-flight ticker's period. It is half the throttle: a
// tick at the throttle's own period lands a hair early as often as not, is
// throttled, and the line comes only every other second.
const tickEvery = progressEvery / 2

// watchProgress keeps phase progress alive while a slow request is in
// flight (#605): a ticker every tickEvery prints the phase's counts
// when a request is still out, so a single command-model call that takes
// minutes does not look like a hung run. It runs only when progress
// prints (a terminal). The returned stop ends it and waits for it; it also
// ends with ctx (the scan deadline, a cancel).
func (st *runStats) watchProgress(ctx context.Context) (stop func()) {
	if st == nil || st.progress == nil {
		return func() {}
	}
	t := time.NewTicker(tickEvery)
	end, _ := st.watchTicks(ctx, t.C)
	return func() {
		end()
		t.Stop()
	}
}

// watchTicks prints the in-flight line on every tick until ctx ends or
// stop is called. stop waits for the goroutine, so no line is written
// after it returns; done closes when the goroutine has ended.
func (st *runStats) watchTicks(ctx context.Context, ticks <-chan time.Time) (stop func(), done <-chan struct{}) {
	ctx, cancel := context.WithCancel(ctx)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		for {
			select {
			case <-ctx.Done():
				return
			case t := <-ticks:
				if ctx.Err() != nil {
					return // select picks at random when both are ready
				}
				st.emit(func() string { return st.progress.tick(t, st.sent, st.inFlight) })
			}
		}
	}()
	return func() {
		cancel()
		<-ended
	}, ended
}
