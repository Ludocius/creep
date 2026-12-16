package cli

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/gateway"
)

// printEstimate writes the estimate. It prints counts, tiers and reason
// IDs only, never a path or other repository text, so nothing from the
// scanned code can reach the terminal through it.
func printEstimate(w io.Writer, est *estimateRun) {
	fmt.Fprintln(w, "estimate: no model was called and no connection was opened")
	fmt.Fprintf(w, "walk: %d files, up to %d source files go to discovery whole and redacted; %d paths listed without reading (an ignored, untracked tree counts once)\n",
		len(est.files.paths), est.files.sources(), len(est.files.gaps))
	fmt.Fprintf(w, "calibration: %s\n", est.calibrationLine())
	if n := est.opts.stability; n > 1 {
		fmt.Fprintf(w, "stability: %d runs; every discovery and reader call below is made %d times, each its own call and recording\n", n, n)
	}
	price := pricingFor(est.opts, est.cfg.Model.Contract)
	fmt.Fprintf(w, "%-6s %6s %7s %10s %10s %9s\n", "tier", "calls", "cached", "tokens in", "tokens out", "time")
	for _, t := range est.tiers {
		r := est.rowMeasure(t)
		fmt.Fprintf(w, "%-6s %6d %7d %10d %10d %9s\n", tierLabel(t), r.Calls, r.Cached, r.InputTokens(), r.OutputTokens(), r.Duration())
	}
	for _, t := range est.tiers {
		est.printTierNotes(w, t, price)
	}
	fmt.Fprintf(w, "assumes ~%.1f bytes per token, ~%d output tokens per reply and ~%ds per call (a hosted model; a local CPU model measured ~%ds), one call at a time; cached calls are served from .creep/cache and cost nothing\n",
		float64(gateway.BytesPerTenTokens)/10, estimate.ReplyTokens, estimate.CallSeconds, estimate.CPUCallSeconds)
	switch est.pricing() {
	case gateway.PriceCommandBound:
		fmt.Fprintf(w, "a model CLI reports no usage, so the gateway charges budget.max_tokens a token per byte sent and received plus %d tokens per call, the tool canary included; the plan and the budget values above count that charge, the token columns do not (#488)\n",
			gateway.CommandOverheadTokens)
	case gateway.PriceCommandReported:
		fmt.Fprintf(w, "the model CLI reports its usage, which the gateway charges once it is plausible; each call reserves a token per byte sent plus the reply cap and %d tokens, the tool canary included, and the plan and the budget values above count it at the bytes per token above plus those %d tokens, the token columns do not (#561)\n",
			gateway.CommandOverheadTokens, gateway.CommandOverheadTokens)
	}
}

// rowMeasure is a tier's requests plus calibration when the scan must run it.
func (est *estimateRun) rowMeasure(t tierEstimate) estimate.Measure {
	r := t.requests.Plus(est.canary)
	if est.cal.cached {
		return r
	}
	return r.Plus(est.cal.requests)
}

func (est *estimateRun) calibrationLine() string {
	if est.cal.cached {
		return fmt.Sprintf("cached, tier %s (marked *)", est.cal.tier)
	}
	r := est.cal.requests
	cpu := time.Duration(r.Live()) * estimate.CPUCallSeconds * time.Second
	return fmt.Sprintf("not cached: the scan calibrates first, at least %d calls (~%d tokens in, ~%s at %ds per call, ~%s on a local CPU model), included in every tier; the tier it measures is not known yet",
		r.Calls, r.InputTokens(), r.Duration(), estimate.CallSeconds, cpu)
}

func tierLabel(t tierEstimate) string {
	if t.calibrated {
		return string(t.tier) + " *"
	}
	return string(t.tier)
}

// printTierNotes prints a tier's cost, what it leaves out and the budget
// checks the gateway will apply.
func (est *estimateRun) printTierNotes(w io.Writer, t tierEstimate, price pricing) {
	r := est.rowMeasure(t)
	fmt.Fprintf(w, "tier %s: cost %s\n", t.tier, price.cost(r.InputTokens(), r.OutputTokens()))
	fmt.Fprintf(w, "  discovery: %d calls send %d whole source files; the reader plans %d candidates (%s)\n",
		t.discovery.Calls, t.wholeFiles, t.candidates, candidateSource(t.discovery))
	fmt.Fprintf(w, "  %s\n", est.boundNote(r, t.discovery))
	if len(t.skipped) > 0 {
		fmt.Fprintf(w, "  sinks not evaluated: %s\n", reasonCounts(t.skipped))
	}
	finish := estimate.FitAdvice(est.fit(t, r), est.limits)
	if t.readNote != "" {
		fmt.Fprintf(w, "  %s\n", escapeControl(t.readNote))
		// A run that would stop for its budget gets the to-finish advice
		// first; a second line would repeat its keys (#589 review T1).
		if finish == nil {
			for _, line := range estimate.DepthAdvice(t.depthFit, est.limits) {
				fmt.Fprintf(w, "  %s\n", line)
			}
		}
	}
	if t.partial > 0 {
		fmt.Fprintf(w, "  %d slices cut to fit the tier's budget (partial verdicts)\n", t.partial)
	}
	for _, line := range finish {
		fmt.Fprintf(w, "  %s\n", line)
	}
	if n := t.room.PastCap; n > 0 {
		fmt.Fprintf(w, "  %s\n", estimate.StepCapAdvice(n))
	}
	if t.incomplete != "" {
		fmt.Fprintf(w, "  the scan would end incomplete (reason %s, exit 4)\n", t.incomplete)
	}
}

// candidateSource says where the reader's candidates come from: the
// tripwire, plus the model's proposals in discovery replies recorded in
// .creep/cache, which the estimate reads as the scan would.
func candidateSource(d estimate.Measure) string {
	switch {
	case d.Calls > 0 && d.Live() == 0:
		return "tripwire and the model's cached proposals"
	case d.Cached > 0:
		return "tripwire and the model's cached proposals; the uncached discovery calls may propose more"
	}
	return "tripwire only; the model may propose more"
}

// boundNote says how far the scan can go past the calls counted: those
// are the calls if every reply is valid and an uncached discovery reply
// proposes nothing, so they are a lower bound, never a worst case (#478).
func (est *estimateRun) boundNote(r estimate.Measure, discovery estimate.Measure) string {
	more := fmt.Sprintf("up to %d retries of invalid replies (%d per uncached call)", r.Live()*scanRetries, scanRetries)
	if n := discovery.Live(); n > 0 {
		more += fmt.Sprintf(" and a reader call per sink the model proposes in %d uncached discovery calls", n)
	}
	limit := "budget.max_calls is not set, so nothing caps them"
	if c := est.cfg.Budget.MaxCalls; c > 0 {
		limit = fmt.Sprintf("budget.max_calls stops the scan at %d uncached calls", c)
	}
	return fmt.Sprintf("calls are a lower bound, not a worst case: the scan can make %s; %s", more, limit)
}

// reasonCounts lists counts by reason ID in name order.
func reasonCounts(counts map[string]int) string {
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	slices.Sort(names)
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = fmt.Sprintf("%d %s", counts[name], escapeControl(name))
	}
	return strings.Join(parts, ", ")
}
