package cli

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/reader"
	"github.com/Ludocius/creep/internal/redact"
	"github.com/Ludocius/creep/internal/state"
)

// Assumptions estimate prints with its numbers (ADR 0011).
const (
	// replyEstimateTokens is a typical reader or calibration answer: a
	// short closed-schema JSON object, far below max_tokens.
	replyEstimateTokens = 40
	// callSeconds is an assumed round trip of one call to a hosted model,
	// not a measurement. The scan makes one call at a time, so time is
	// calls times this.
	callSeconds = 5
	// cpuCallSeconds is what one call took on a local CPU model: the
	// 1.5B qwen2.5-coder on Ollama, 4-core laptop, no GPU, calibrated in
	// 20 min 18 s over 108 calls (#367). estimate prints it beside the
	// assumption, because a local model can be twice as slow or more.
	cpuCallSeconds = 11
)

// errNoModelCall is what every estimate request returns instead of a reply
// from a model: the send function it reaches has no transport at all.
var errNoModelCall = errors.New("estimate makes no model calls")

// requestMeasure adds up the requests a scan would make.
type requestMeasure struct {
	calls   int // requests the scan would make
	cached  int // of those, recorded in .creep/cache: served without the model
	inBytes int // request bytes of the uncached ones
	// settled is what the gateway charges the uncached ones once each
	// reply's count replaces its reservation, gateway.CallTokens: request
	// bytes at the gateway's ratio plus the whole reply cap (#520), or a
	// command model's charge (#488), the cost planBudget plans a step at.
	settled int
	// headroom is the most any one uncached call reserves past what it
	// settles to: the gateway admits a call only while its whole
	// reservation (gateway.ReservedTokens) still fits.
	headroom int
}

// tokensNeeded is the least budget.max_tokens that admits every uncached
// call counted, one at a time as the scan sends them.
func (r requestMeasure) tokensNeeded() int { return r.settled + r.headroom }

func (r requestMeasure) live() int { return r.calls - r.cached }

func (r requestMeasure) inputTokens() int {
	// The gateway's typical ratio. A command call is charged more: a token
	// per byte plus gateway.CommandOverheadTokens (#488).
	return gateway.EstimateTokens(r.inBytes)
}

func (r requestMeasure) outputTokens() int { return r.live() * replyEstimateTokens }

func (r requestMeasure) duration() time.Duration {
	return time.Duration(r.live()) * callSeconds * time.Second
}

func (r requestMeasure) plus(o requestMeasure) requestMeasure {
	return requestMeasure{
		calls: r.calls + o.calls, cached: r.cached + o.cached, inBytes: r.inBytes + o.inBytes,
		settled: r.settled + o.settled, headroom: max(r.headroom, o.headroom),
	}
}

// add counts one uncached call. The reply cap is what the gateway reserves
// past the request bytes (models.Complete reserves both).
func (r *requestMeasure) add(c gateway.Call) {
	bytes, command := len(c.Payload), gateway.IsCommandEndpoint(c.Endpoint)
	settles := gateway.CallTokens(command, bytes, max(c.ReserveTokens-bytes, 0))
	r.inBytes += bytes
	r.settled += settles
	r.headroom = max(r.headroom, gateway.ReservedTokens(command, c.ReserveTokens)-settles)
}

// meter is a models.SendFunc that measures each request and never sends
// it: it holds no client, no dialer and no gateway link. A request the
// scan would serve from .creep/cache gets that recording, as the scan's
// does, so what follows from it (sinks the model proposed, the retry of an
// invalid reply) is counted too (#478).
type meter struct {
	requestMeasure
	cache *state.Store   // run-state cache for lookups, or nil
	reply *gateway.Reply // canned reply; nil fails every uncached request
}

func (m *meter) send(_ context.Context, c gateway.Call) (*gateway.Reply, error) {
	m.calls++
	if body, ok := m.recorded(c); ok {
		m.cached++
		return &gateway.Reply{ID: "replay", Status: 200, Body: body}, nil
	}
	m.add(c)
	if m.reply == nil {
		return nil, errNoModelCall
	}
	return m.reply, nil
}

// recorded returns the recording a default scan would serve c from
// .creep/cache. The key is the scan's own (cacheKey over the exact body),
// so only the same request on the same model counts.
func (m *meter) recorded(c gateway.Call) ([]byte, bool) {
	if m.cache == nil {
		return nil, false
	}
	body, ok, err := m.cache.Lookup(cacheKey(c))
	return body, err == nil && ok
}

// answering is a meter on the run-state cache that answers every uncached
// request with answer, a JSON object, in the measured contract's format.
func (est *estimateRun) answering(answer string) *meter {
	body := cannedReply(measureContract(est.cfg.Model), answer)
	return &meter{cache: est.cache, reply: &gateway.Reply{ID: "estimate", Status: 200, Body: body}}
}

// readerRequests sends each slice through Evaluate to the meter, once per
// --stability sample with the sample's own label, so the bodies and cache
// keys are the reader's own, byte for byte.
func (m *meter) readerRequests(ctx context.Context, cfg config.Model, tier reader.Tier, slices []reader.Slice, samples int) error {
	for k := 1; k <= max(samples, 1); k++ {
		model, err := measureModel(cfg, sampleSend(k, m.send))
		if err != nil {
			return err
		}
		for _, s := range slices {
			if _, err := reader.Evaluate(ctx, model, tier, s); badRequest(err) {
				return err
			}
		}
	}
	return nil
}

// badRequest reports an error that means estimate built a request the
// scan would not. Any other is the meter's refusal or a recorded answer
// the scan would count as invalid, never a reason to stop the estimate.
func badRequest(err error) bool {
	return errors.Is(err, models.ErrRequest) || errors.Is(err, models.ErrOptions)
}

// calibrationEstimate is whether the scan has to calibrate first.
type calibrationEstimate struct {
	cached   bool
	tier     calibrate.Tier
	requests requestMeasure // when not cached: at least these requests
}

func (est *estimateRun) calibration(ctx context.Context, deps scanDeps) (calibrationEstimate, error) {
	c, ok, err := est.cachedCalibration(ctx, deps)
	if err != nil || ok {
		return c, err
	}
	return est.measureCalibration(ctx)
}

// cachedCalibration looks the model's calibration up in the user cache, as
// scan does: the same key (the scan's model identity and settings, #478),
// cache only, and a model that cannot send in case a lookup tried to.
func (est *estimateRun) cachedCalibration(ctx context.Context, deps scanDeps) (calibrationEstimate, bool, error) {
	m := est.cfg.Model
	if est.opts.recalibrate || checkModelConfig(m) != nil || est.cfg.Calibration.CacheDays <= 0 {
		return calibrationEstimate{}, false, nil
	}
	red, err := redact.New()
	if err != nil {
		return calibrationEstimate{}, false, err
	}
	model, err := measureModel(m, (&meter{}).send)
	if err != nil {
		return calibrationEstimate{}, false, err
	}
	opts := calibrationOptions(est.cfg, model, red, os.Getenv)
	opts.CacheOnly = true
	cal, err := deps.calibrate(ctx, opts)
	switch {
	case errors.Is(err, calibrate.ErrNotCached), errors.Is(err, errNoModelCall):
		return calibrationEstimate{}, false, nil
	case err != nil:
		return calibrationEstimate{}, false, err
	}
	return calibrationEstimate{cached: true, tier: cal.Tier}, true, nil
}

// unparsedAnswer is an answer that fails every calibration schema:
// calibration counts it as invalid and goes on, so one pass meters every
// task and probe without a model.
const unparsedAnswer = `{}`

// measureCalibration runs calibration against the meter. It is a lower
// bound: a model that passes the first context probe is sent larger ones,
// and an invalid reply is retried. Each request is measured once, without
// its retry, which the printed bound counts instead. Nothing is stored;
// the result is thrown away.
func (est *estimateRun) measureCalibration(ctx context.Context) (calibrationEstimate, error) {
	red, err := redact.New()
	if err != nil {
		return calibrationEstimate{}, err
	}
	m := est.answering(unparsedAnswer)
	opts := measureOptions(est.cfg.Model, m.send)
	opts.Retries = 0
	model, err := models.NewHTTP(opts)
	if err != nil {
		return calibrationEstimate{}, err
	}
	_, _ = calibrate.Run(ctx, calibrate.Options{Seed: calibrationSeed, Model: model, Redactor: red})
	return calibrationEstimate{requests: m.requestMeasure}, ctx.Err()
}
