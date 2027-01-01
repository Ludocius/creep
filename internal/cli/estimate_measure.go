package cli

import (
	"context"
	"errors"
	"os"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/reader"
	"github.com/Ludocius/creep/internal/redact"
	"github.com/Ludocius/creep/internal/state"
)

// meterOn is a meter that serves a request the scan would serve from
// cache, the run-state cache, with that recording. The key is the scan's
// own (cacheKey over the exact body), so only the same request on the same
// model counts, and a recording the scan would ask again past
// (session.askMode) is not served; a nil cache looks nothing up.
func meterOn(cache *state.Store, readable func(body []byte) bool) *estimate.Meter {
	if cache == nil {
		return &estimate.Meter{}
	}
	return &estimate.Meter{Lookup: func(c gateway.Call) ([]byte, bool) {
		body, ok, err := cache.Lookup(cacheKey(c))
		return body, err == nil && ok && readable(body)
	}}
}

// answering is a meter on the run-state cache that answers every uncached
// request with answer, a JSON object, in the measured contract's format.
func (est *estimateRun) answering(answer string) *estimate.Meter {
	opts := measureOptions(est.cfg.Model, nil)
	m := meterOn(est.cache, opts.Readable)
	body := models.CannedReply(opts, answer)
	m.Reply = &gateway.Reply{ID: "estimate", Status: 200, Body: body}
	return m
}

// readerRequests sends each slice through Evaluate to the meter, once per
// --stability sample with the sample's own label, so the bodies and cache
// keys are the reader's own, byte for byte.
func readerRequests(ctx context.Context, m *estimate.Meter, cfg config.Model, tier reader.Tier, slices []reader.Slice, samples int) error {
	for k := 1; k <= max(samples, 1); k++ {
		model, err := measureModel(cfg, sampleSend(k, m.Send))
		if err != nil {
			return err
		}
		for _, s := range slices {
			if _, err := reader.Evaluate(ctx, model, tier, s); estimate.BadRequest(err) {
				return err
			}
		}
	}
	return nil
}

// calibrationEstimate is whether the scan has to calibrate first.
type calibrationEstimate struct {
	cached   bool
	tier     calibrate.Tier
	requests estimate.Measure // when not cached: at least these requests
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
	model, err := measureModel(m, (&estimate.Meter{}).Send)
	if err != nil {
		return calibrationEstimate{}, false, err
	}
	opts := calibrationOptions(est.cfg, model, red, os.Getenv)
	opts.CacheOnly = true
	cal, err := deps.calibrate(ctx, opts)
	switch {
	case errors.Is(err, calibrate.ErrNotCached), errors.Is(err, estimate.ErrNoModelCall):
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
	opts := measureOptions(est.cfg.Model, m.Send)
	opts.Retries = 0
	model, err := models.NewHTTP(opts)
	if err != nil {
		return calibrationEstimate{}, err
	}
	_, _ = calibrate.Run(ctx, calibrate.Options{Seed: calibrationSeed, Model: model, Redactor: red})
	return calibrationEstimate{requests: m.Measure}, ctx.Err()
}
