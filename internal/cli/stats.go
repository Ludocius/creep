package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
)

// Scan phases, in pipeline order. --stats prints them by these IDs.
const (
	phaseWalk      = "walk"
	phaseCalibrate = "calibrate"
	phaseDiscover  = "discover"
	phasePlan      = "plan"
	phaseRead      = "read"
	phaseReport    = "report"
)

// runStats counts what one scan spent (--stats, ADR 0011). It holds only
// phase IDs, numbers and the model's own purpose labels, never repository
// text, so printing it cannot leak or inject anything from the scan.
type runStats struct {
	now func() time.Time

	mu        sync.Mutex
	phases    []phaseTime
	requests  int // model requests the pipeline made
	sent      int // requests the gateway sent: egress.log holds their request line
	refused   int // requests the gateway refused with nothing sent (gateway.ErrNotSent, #715)
	inFlight  int // requests at the transport that have not returned (#605)
	cached    int // requests served from the run-state cache
	failed    int // requests that ended in an error, a reply other than 200 or a CLI's own error
	usage     gateway.Usage
	cacheUse  gateway.Usage // tokens the recorded replies report: not spent again
	noUsage   int           // sent replies that reported no token count
	estimated int           // sent replies whose tokens the gateway estimated (#483)
	byPurpose map[string]int
	cal       calibrationCost // the calibrate-* requests alone (#363)
	spent     int64           // usage's tokens in plus out, exact on a 32-bit int
	maxTokens int             // budget.max_tokens; 0 prints no overrun line
	readNote  string          // tier L read at tier M's step (#545): counts and tier names only
	progress  *phaseProgress  // plain terminal phase lines (#572); nil prints nothing
	live      *liveLine       // the progress trail that replaces them (#809); nil draws nothing
	log       stderrLog       // debug phase lines at log.level debug (#714)
	cmd       string          // the command those lines name
	// batches holds what became of each discovery batch this run: a call
	// reached the transport, the cache served it, or neither (#716).
	batches map[uint32]batchFate
	// rejected counts the replies models.Complete rejected, by reason.
	rejected [models.Rejections]int
	// commandReported is models.Options.CommandReported of the run's model.
	commandReported func(body []byte) bool
	// staleRejected and staleRefusals are those of them the cache served.
	staleRejected, staleRefusals int
}

// setReadNote records the reader-depth line (planStep.readNote), "" for none.
func (st *runStats) setReadNote(note string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.readNote = note
}

type phaseTime struct {
	name string
	took time.Duration
}

func newRunStats(now func() time.Time) *runStats {
	if now == nil {
		now = time.Now
	}
	return &runStats{now: now, byPurpose: map[string]int{}}
}

// start times a phase and prints it on a terminal; the returned func
// records it.
func (st *runStats) start(name string) func() {
	st.enter(name)
	began := st.now()
	return func() {
		took := st.now().Sub(began)
		var debug string
		st.emit(func() string {
			st.progress.leave()
			st.phases = append(st.phases, phaseTime{name: name, took: took})
			debug = fmt.Sprintf("phase %s took %s; requests so far: %d, %d sent, %d refused, %d from cache, %d failed",
				name, took.Round(time.Millisecond), st.requests, st.sent, st.refused, st.cached, st.failed)
			return ""
		})
		// Printed after the unlock: a stalled terminal never holds the lock
		// every model call takes.
		st.log.debugf(st.cmd, "%s", debug)
	}
}

// enter prints the phase a scan has reached on a terminal (#572).
func (st *runStats) enter(name string) {
	if st == nil {
		return
	}
	st.live.enter(name)
	st.emit(func() string { return st.progress.enter(name, st.sent) })
}

// planRead gives the read phase's progress the hypotheses it asks about.
func (st *runStats) planRead(hypotheses int) {
	if st == nil {
		return
	}
	st.live.plan(hypotheses)
	st.mu.Lock()
	defer st.mu.Unlock()
	st.progress.plan(hypotheses)
}

// sentMark is the context key the inner wrapper uses to tell the outer one
// that this request reached the transport (it was not served from cache).
type sentMark struct{}

// cacheHitMark is the context key respondingSend uses to tell the outer
// wrapper that the run-state cache served this request's reply.
type cacheHitMark struct{}

// countRequests wraps the cached send: every request the pipeline makes.
// A discovery batch whose reply the cache served is marked cached; one
// that was neither sent nor served (a replay miss, a passed deadline) is
// marked nothing, so the report never claims the cache served it (#716).
func (st *runStats) countRequests(send models.SendFunc) models.SendFunc {
	return func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
		sent, hit := new(bool), new(bool)
		ctx = context.WithValue(context.WithValue(ctx, sentMark{}, sent), cacheHitMark{}, hit)
		r, err := send(ctx, c)
		st.addRequest(c, r, err, *sent)
		if *hit && !*sent {
			st.markBatch(discover.CallBatch(ctx), batchCached)
		}
		return r, err
	}
}

// countSent wraps the transport: only requests the cache did not serve.
// One the gateway refused before its request line (no consent, no budget,
// an invalid call, a slot wait ended by ctx) counts as refused, not sent,
// and leaves its discovery batch unmarked, so --stats and the report's
// sent files agree with egress.log (#715, #728).
func (st *runStats) countSent(send models.SendFunc) models.SendFunc {
	return func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
		mark, counted := ctx.Value(sentMark{}).(*bool)
		if counted {
			*mark = true
		}
		st.begin()
		r, err := send(ctx, c)
		if errors.Is(err, gateway.ErrNotSent) {
			st.addRefused()
			return r, err
		}
		st.markBatch(discover.CallBatch(ctx), batchSent)
		// No addRequest follows for the tool canary, so its failure counts here.
		if !counted && st.callFailed(r, err, true) {
			st.addFailed()
		}
		st.addSent(c, r, err)
		return r, err
	}
}

// addRefused counts a request the gateway refused with nothing sent.
func (st *runStats) addRefused() {
	st.emit(func() string {
		st.inFlight = max(st.inFlight-1, 0)
		st.refused++
		return ""
	})
}

func (st *runStats) addRequest(c gateway.Call, r *gateway.Reply, err error, sent bool) {
	failed := st.callFailed(r, err, sent)
	st.mu.Lock()
	defer st.mu.Unlock()
	st.requests++
	st.byPurpose[c.Purpose]++
	if isCalibration(c) {
		st.cal.Requests++
	}
	switch {
	case failed:
		st.failed++
	case !sent:
		st.cached++
		if u, ok := replyUsage(c, r); ok {
			st.cacheUse = addUsage(st.cacheUse, u)
		}
	}
}

// markBatch records what became of a call of discovery batch b; 0 is a
// call discovery did not make. Sent outranks cached: a batch with any call
// at the transport counts as sent.
func (st *runStats) markBatch(b uint32, fate batchFate) {
	if b == 0 {
		return
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.batches == nil {
		st.batches = map[uint32]batchFate{}
	}
	st.batches[b] = max(st.batches[b], fate)
}

// batchOrigin is what became of discovery batch b this run, so the report
// counts its files as sent, served from the cache, or neither (#716).
func (st *runStats) batchOrigin(b uint32) batchFate {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.batches[b]
}

// begin counts a request the transport is about to send as in flight.
func (st *runStats) begin() {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.inFlight++
}

// addSent counts a returned request and prints the phase's counts.
func (st *runStats) addSent(c gateway.Call, r *gateway.Reply, err error) {
	st.emit(func() string {
		st.inFlight = max(st.inFlight-1, 0)
		st.recordSentLocked(c, r, err)
		st.live.sent(st.sent)
		return st.progress.sent(st.sent, st.inFlight)
	})
}

func (st *runStats) recordSentLocked(c gateway.Call, r *gateway.Reply, err error) {
	st.sent++
	if isCalibration(c) {
		st.cal.Sent++
	}
	if !succeeded(r, err) {
		return
	}
	u, ok := replyUsage(c, r)
	if !ok {
		st.noUsage++
		return
	}
	if r.TokensEstimated {
		st.estimated++
	}
	st.usage = addUsage(st.usage, u)
	st.spent += int64(u.InputTokens) + int64(u.OutputTokens)
	if isCalibration(c) {
		st.cal.Usage = addUsage(st.cal.Usage, u)
	}
}

// succeeded reports a 200 reply. The gateway and the run-state cache return
// a 429 or 500 with no error, so the status counts too (#222).
func succeeded(r *gateway.Reply, err error) bool {
	return err == nil && r != nil && r.Status == 200
}

// replyUsage is what the gateway charged for a sent reply (its own count,
// an estimate for a command model, #483), else what the reply reports: a
// reply from the run-state cache carries no gateway count.
func replyUsage(c gateway.Call, r *gateway.Reply) (gateway.Usage, bool) {
	if r != nil && r.Tokens != nil {
		return *r.Tokens, true
	}
	if r == nil || c.Usage == nil {
		return gateway.Usage{}, false
	}
	return c.Usage(r.Body)
}

// addUsage adds two counts, saturating at math.MaxInt so a 32-bit int
// (GOARCH=386) never wraps a large run's total into a small or negative one.
func addUsage(a, b gateway.Usage) gateway.Usage {
	return gateway.Usage{InputTokens: addTokens(a.InputTokens, b.InputTokens), OutputTokens: addTokens(a.OutputTokens, b.OutputTokens)}
}

func addTokens(a, b int) int {
	if b > 0 && a > math.MaxInt-b {
		return math.MaxInt
	}
	return a + b
}

// overrunLocked is how many tokens this invocation's sent replies spent
// past budget.max_tokens, or 0. The gateway counts a reply's usage in full,
// past its reservation, so the calls that fill the run can end above the
// limit (#546). It counts only what this invocation sent: a resumed run's
// earlier spend, which the gateway charges from egress.log, is not included.
// spent is int64, so the sum is exact even where int is 32 bits.
func (st *runStats) overrunLocked() int64 {
	if st.maxTokens <= 0 {
		return 0
	}
	return max(st.spent-int64(st.maxTokens), 0)
}

// print writes the stats block. Purpose labels are the pipeline's own
// constants; they are escaped anyway, as everything printed is.
func (st *runStats) print(w io.Writer, p pricing) {
	st.mu.Lock()
	defer st.mu.Unlock()
	fmt.Fprintln(w, "stats:")
	fmt.Fprintf(w, "  phases: %s\n", st.phaseList())
	fmt.Fprintf(w, "  calibration: %s\n", st.calibrationCostLocked().text())
	if st.readNote != "" {
		fmt.Fprintf(w, "  %s\n", escapeControl(st.readNote))
	}
	fmt.Fprintf(w, "  model requests: %d (%d sent, %d from cache, %d failed; cache hit rate %s)\n",
		st.requests, st.sent, st.cached, st.failed, percent(st.cached, st.requests))
	if st.refused > 0 {
		// The tool canary is sent outside the pipeline's requests, so a
		// refused canary is counted here only (#715).
		fmt.Fprintf(w, "  refused by the gateway before sending: %d (consent, budget or an invalid call; egress.log has no request for them)\n", st.refused)
	}
	if len(st.byPurpose) > 0 {
		fmt.Fprintf(w, "  by purpose: %s\n", st.purposeList())
	}
	if line := st.rejectedLocked(); line != "" {
		fmt.Fprintf(w, "  %s\n", line)
	}
	fmt.Fprintf(w, "  tokens sent: %d in, %d out", st.usage.InputTokens, st.usage.OutputTokens)
	if st.estimated > 0 {
		fmt.Fprintf(w, " (%d replies estimated from bytes: a model CLI reports no count)", st.estimated)
	}
	if st.noUsage > 0 {
		fmt.Fprintf(w, " (%d replies reported no count)", st.noUsage)
	}
	fmt.Fprintf(w, "\n  tokens served from cache: %d in, %d out\n", st.cacheUse.InputTokens, st.cacheUse.OutputTokens)
	if over := st.overrunLocked(); over > 0 {
		fmt.Fprintf(w, "  %s (%d) passed by %d tokens: a call is counted in full after its reply, so the calls that fill the run can pass it (#546)\n",
			config.KeyMaxTokens, st.maxTokens, over)
	}
	cost := p.cost(st.usage.InputTokens, st.usage.OutputTokens)
	if st.estimated > 0 && !p.quota && (p.in != 0 || p.out != 0) {
		cost += " (estimated)" // priced on tokens estimated from bytes (#483)
	}
	fmt.Fprintf(w, "  cost: %s\n", cost)
}

func (st *runStats) phaseList() string {
	parts := make([]string, len(st.phases))
	for i, ph := range st.phases {
		parts[i] = fmt.Sprintf("%s %s", ph.name, ph.took.Round(time.Millisecond))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

func (st *runStats) purposeList() string {
	names := make([]string, 0, len(st.byPurpose))
	for name := range st.byPurpose {
		names = append(names, name)
	}
	slices.Sort(names)
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = fmt.Sprintf("%s %d", escapeControl(name), st.byPurpose[name])
	}
	return strings.Join(parts, ", ")
}

// percent is part of whole as a rounded percentage, or "n/a" for none.
func percent(part, whole int) string {
	if whole == 0 {
		return "n/a"
	}
	return fmt.Sprintf("%d%%", (part*100+whole/2)/whole)
}
