package cli

import (
	"context"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/redact"
)

// emptyDiscovery is a discovery answer that proposes nothing. The meter
// answers every uncached discovery request with it, so discovery goes on
// to the next batch and every batch is built and measured; no model sees it.
const emptyDiscovery = `{"entries":[],"sinks":[],"auth":[]}`

// measureDiscovery runs discovery at tier against the meter: every batch
// the scan would send, once per --stability sample with the sample's own
// label, is built from the same redacted files, seed and prompt, and
// measured, never sent (ADR 0017 D1, ADR 0011 option B). The requests are
// the scan's own, in its wire format, so a batch the scan would serve from
// .creep/cache is served its recording here too, and the sinks the model
// proposed in it are planned and read (#478). red is the tier's redactor,
// shared with the reader stage as the scan shares it, so placeholders
// number alike and the slices match the scan's cached requests.
//
// The empty answers miss every canary. The estimate predicts what cannot
// be evaluated, not what the model will say, so a batch whose only fault
// is that is counted as read in full; for an uncached batch the candidates
// are the tripwire's, the reader's floor (the model may propose more).
func (est *estimateRun) measureDiscovery(ctx context.Context, tier calibrate.Tier, red *redact.Redactor, t *tierEstimate) (repoScan, error) {
	dtier, err := discoverTier(tier)
	if err != nil {
		return repoScan{}, err
	}
	m := est.answering(emptyDiscovery)
	cfg := est.cfg.Model
	model, err := measureModel(cfg, m.Send)
	if err != nil {
		return repoScan{}, err
	}
	reruns, err := rerunModels(est.opts.stability, func(k int) (*models.HTTP, error) { return measureModel(cfg, sampleSend(k, m.Send)) })
	if err != nil {
		return repoScan{}, err
	}
	d := discover.Discoverer{Redactor: red, Model: model, Reruns: reruns, Tier: dtier, Seed: est.seed, Read: readRepoFile(est.repo)}
	res, marks, err := runDiscovery(ctx, d, est.files)
	if err != nil {
		return repoScan{}, err
	}
	assumeCanaryFound(res.Files)
	rs := discoverRepoResult(res, est.files, marks, everyBatchSent)
	t.discovery, t.requests = m.Measure, m.Measure
	t.wholeFiles, t.candidates = rs.disc.WholeFiles, len(rs.res.Sinks)
	return rs, nil
}

// assumeCanaryFound counts a file whose batch missed the canary as read in
// full: here only because the meter's answer is empty.
func assumeCanaryFound(files []discover.File) {
	for i := range files {
		if files[i].Coverage == discover.CoverageCanaryMissed {
			files[i].Coverage, files[i].Reason = discover.CoverageReadFull, discover.ReasonNone
		}
	}
}
