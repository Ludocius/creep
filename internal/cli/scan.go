package cli

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/reader"
	"github.com/Ludocius/creep/internal/recipe"
	"github.com/Ludocius/creep/internal/redact"
	"github.com/Ludocius/creep/internal/report"
	"github.com/Ludocius/creep/internal/state"
	"github.com/Ludocius/creep/internal/termview"
)

const (
	// replyTokens is each model reply's max_tokens.
	replyTokens = 1024
	// calibrationSeed fixes the calibration tasks, so every scan of one
	// model shares the cached tier (ADR 0009).
	calibrationSeed = 1
)

// session is one scan's open resources.
type session struct {
	cfg  config.Config
	opts globalOptions
	// limits is the budget and which keys creep.yaml set (#473).
	limits estimate.Limits
	deps   scanDeps
	store  *state.Store
	run    *state.Run
	link   modelLink
	model  *models.HTTP
	// readable is models.Options.Readable of the run's model.
	readable func(body []byte) bool
	// reruns are the clients of --stability's samples 2 to N (ADR 0024).
	reruns []*models.HTTP
	red    *redact.Redactor
	// detections are red's: the slicer reads files discovery already
	// redacted, so each content is detected once (#823).
	detections redact.Detections
	repo       *os.Root
	stats      *runStats
	// stopProgress ends the in-flight progress ticker (#605).
	stopProgress func()
	// live is the progress trail on a terminal (#809), nil elsewhere.
	live *termview.Live
	cmd  string    // "creep scan" or "creep resume", the prefix of its notices
	log  stderrLog // stderr by log.level (#714): warnings, notices, debug lines
	gate runGate   // the mode and the gate that judges the run (#28)
	// changed is the --changed list, nil for a full scan, and incremental
	// the scope the walk applied it with (#26).
	changed     *changedList
	incremental report.Incremental
	// vendorBytes is the walk's bytes listed vendor (report.VendorSkipped).
	vendorBytes int64
	// vendorCap is the ignore-pattern cap the walk went past, "" for none.
	vendorCap string
	// baseline is --baseline, read before the run opened anything (#27).
	baseline *scanBaseline
	// installed are the recipes creep.lock verified before the run opened
	// anything; recipes are those whose fixtures passed at the calibrated
	// tier (checkRecipes), the only ones the reader gets hints from.
	installed []installedRecipe
	recipes   []*recipe.Recipe
	// staleReports are the report names the run could not remove when it
	// opened its state; the scan goes on and fails its exit code (#209).
	staleReports []error
	// resume is what a resumed run had finished (#335), served from
	// recordings only, and the run's scan time; empty for a scan.
	resume resumeState
	// boxID names the run's sandbox: the run ID, or for a resumed run a
	// fresh name, so it never meets what the interrupted run built.
	boxID string
}

// scanResult is what the pipeline decided, for the report.
type scanResult struct {
	findings []report.Finding
	gaps     []report.NotEvaluated
	stop     string // why the run stopped early, or ""
	planned  bool   // false when the planner refused the input or never ran
	disc     report.Discovery
	scanners scannerRun
	verify   report.Verification // the sandbox's outcome (#23)
	// slices holds the reader's slice behind each probable finding, by
	// finding index, for the PoC request (#25).
	slices map[int]reader.Slice
	// readNote says tier L read at tier M's step (#545), or "".
	readNote string
	// readTier is the report's run read_tier (#570): the lower tier whose
	// step the reader used, or "" at the calibrated tier's own.
	readTier string
}

// openSession checks the model settings before touching the disk, then
// opens the state store and the run (openState for a scan, a reopened run
// for resume), the model link and the repository. The redactor stops with
// ctx. cmd names the command on its terminal phase lines (#572).
func openSession(ctx context.Context, e env, in scanInputs, cmd string, open func(*session) error) (*session, error) {
	r := in.resolved
	if err := checkModelConfig(r.Config.Model); err != nil {
		return nil, withConfigFile(err, e.opts.configPath)
	}
	s := &session{cfg: r.Config, limits: estimate.NewLimits(r), opts: e.opts, deps: e.deps, stats: newRunStats(e.deps.now),
		gate: in.gate, changed: in.changed, baseline: in.baseline, installed: in.recipes, cmd: cmd}
	s.log = newStderrLog(e.stderr, r.Config.Log.Level)
	e.stderr = s.startLive(e)
	s.log.w = e.stderr
	s.stats.live = s.live
	s.stats.maxTokens = r.Config.Budget.MaxTokens
	s.stats.log, s.stats.cmd = s.log, cmd
	s.stats.progress = newPhaseProgress(s.log.info(), cmd, e.deps.now)
	s.stopProgress = s.stats.watchProgress(ctx)
	if err := open(s); err != nil {
		s.close()
		return nil, err
	}
	if err := s.connect(ctx, e, r); err != nil {
		s.close()
		return nil, err
	}
	var err error
	if s.repo, err = os.OpenRoot("."); err != nil {
		s.close()
		return nil, fmt.Errorf("open repository: %w", err)
	}
	return s, nil
}

// connect opens the model link into the run's directory, then the client
// and redactor every model call of the run goes through.
func (s *session) connect(ctx context.Context, e env, r *config.Resolved) error {
	link, err := e.deps.connect(r, s.run.Dir(), e.stderr)
	if err != nil {
		return err
	}
	s.link = link
	return s.openModel(ctx)
}

func checkModelConfig(m config.Model) error {
	switch {
	case m.Contract == "command" && m.Run == "":
		return errors.New("model.run must be set for contract command (user config, --config, --model-run or CREEP_POLICY)")
	case m.Contract == "command":
		return nil
	case m.Contract != "openai" && m.Contract != "anthropic":
		return fmt.Errorf("model.contract %q is not supported by scan", m.Contract)
	case m.Endpoint == "" && m.Name == "":
		return errNoModel
	case m.Endpoint == "":
		return errors.New("model.endpoint must be set: model.name is set without it (user config, --config or CREEP_POLICY)")
	case m.Name == "":
		return errors.New("model.name must be set: model.endpoint is set without it (user config, --config or CREEP_POLICY)")
	}
	return nil
}

func (s *session) openState() error {
	// The run holds the state lock: a second scan must fail on it before
	// it removes reports the first one is writing.
	if err := s.openRun(); err != nil {
		return err
	}
	s.staleReports = removeReports(s.store.Root())
	return nil
}

// openRun opens the state store and a new run, which holds the state lock.
// Its header records the settings a resume must match (#335).
func (s *session) openRun() error {
	var err error
	if s.store, err = state.OpenUser(stateDir); err != nil {
		return err
	}
	header, err := s.header()
	if err != nil {
		return err
	}
	if s.run, err = s.store.NewRunWith(s.mode(), header); err != nil {
		return err
	}
	s.boxID = s.run.ID()
	return nil
}

func (s *session) mode() state.Mode {
	switch {
	case s.opts.record:
		return state.ModeRecord
	case s.opts.replay:
		return state.ModeReplay
	}
	return state.ModeLive
}

func (s *session) openModel(ctx context.Context) error {
	var err error
	if s.model, err = s.sampleModel(1); err != nil {
		return err
	}
	if s.reruns, err = rerunModels(s.opts.stability, s.sampleModel); err != nil {
		return err
	}
	s.red, err = s.detections.NewRedactor(ctx)
	return err
}

// sampleModel is the client of one sample: every one goes through the
// run-state cache, the stats and the gateway, sample k's calls labeled
// for it (sampleSend).
func (s *session) sampleModel(k int) (*models.HTTP, error) {
	send := s.stats.countRequests(sampleSend(k, respondingSend(s.respond, s.stats.countSent(s.link.send))))
	opts, err := sessionModelOptions(s.cfg.Model, s.link.command, send)
	if err != nil {
		return nil, err
	}
	opts.Rejected, s.readable, s.stats.commandReported = s.stats.reject, opts.Readable, opts.CommandReported
	return models.NewHTTP(opts)
}

// checkTools runs the tool canary once per run before calibration, so no
// repository text reaches a CLI that has tools. A replay starts no program.
func (s *session) checkTools(ctx context.Context) error {
	if s.mode() == state.ModeReplay {
		return nil
	}
	err := checkTools(ctx, models.NewCanary(), s.cfg.Model, modelLink{send: s.stats.countSent(s.link.send), command: s.link.command})
	if err != nil && !errors.Is(err, gateway.ErrNotSent) {
		s.stats.addFailed() // countRequests, which counts the others, never sees it
	}
	return adviseCall(s.link, err)
}

// scanRetries is how often the scan retries an invalid reply, for every
// contract; each retry is one more call, which estimate counts as a bound.
const scanRetries = 1

// modelOptions are the scan's model settings. estimate measures requests
// with the same options, so its request bodies and cache keys are the ones
// the scan would send.
func modelOptions(m config.Model, key models.Key, send models.SendFunc) models.Options {
	structured := models.StructuredSchema
	if m.Contract == "anthropic" {
		structured = models.StructuredTools
	}
	return models.Options{
		Contract: m.Contract, Endpoint: m.Endpoint, Model: m.Name, Key: key,
		Structured: structured, MaxOutputTokens: replyTokens, Retries: scanRetries, Send: send,
	}
}

func (s *session) close() {
	if s.stopProgress != nil {
		s.stopProgress()
	}
	s.live.Close()
	if s.repo != nil {
		_ = s.repo.Close()
	}
	if s.link.close != nil {
		_ = s.link.close()
	}
	if s.run != nil {
		_ = s.run.Close()
	}
	if s.store != nil {
		_ = s.store.Close()
	}
}

// calibrate measures the model, or reads its cached tier, under the
// calibrate phase of --stats.
func (s *session) calibrate(ctx context.Context) (calibrate.Calibration, error) {
	defer s.stats.start(phaseCalibrate)()
	opts := calibrationOptions(s.cfg, s.model, s.red, os.Getenv)
	opts.Recalibrate = s.opts.recalibrate
	cal, err := s.deps.calibrate(ctx, opts)
	return cal, adviseCall(s.link, err)
}

// scan runs discovery, the planner and the reader over the walked files.
func (s *session) scan(ctx context.Context, tier calibrate.Tier, files repoFiles) (scanResult, error) {
	rs, err := s.discover(ctx, tier, files)
	if err != nil {
		return scanResult{}, err
	}
	res, err := s.planAndRead(ctx, tier, rs)
	s.log.debugf(s.cmd, "%d redaction detections", s.detections.Count())
	res.disc = rs.disc
	return res, err
}

// planAndRead plans every candidate and asks the reader about each
// hypothesis. A repository with no candidate plans nothing and reads
// nothing; whether that is complete is the files' to say (ADR 0017 D2).
func (s *session) planAndRead(ctx context.Context, tier calibrate.Tier, rs repoScan) (scanResult, error) {
	if _, _, err := planReadTiers(tier); err != nil {
		return scanResult{}, err
	}
	findings := baseFindings(rs)
	left, err := s.planLeft()
	if err != nil {
		return scanResult{}, err
	}
	done := s.stats.start(phasePlan)
	st, err := choosePlanStep(rs, tier, s.cfg.Budget.MaxTokens, left, s.opts.stability, len(s.recipes) > 0, modelPricing(s.cfg.Model))
	if err != nil {
		done()
		return scanResult{}, err
	}
	rtier := st.rtier
	plan, err := planSinks(rs, st.ptier, st.budget, findings, s.deps.planned)
	done()
	if errors.Is(err, planner.ErrInput) {
		s.live.StopAt(stopWords(reasonPlannerRejected))
		return rejectedScan(findings, rs.gaps), nil
	}
	if err != nil {
		return scanResult{}, err
	}
	reads := newDeadlineReads(ctx, readRepoFile(s.repo))
	model, reruns := s.phaseModels("the reader")
	stage := readStage{model: model, reruns: reruns, tier: rtier, reads: reads, slicer: reader.Slicer{Redactor: s.red, Tier: rtier, Read: reads.Read},
		kept: map[int]reader.Slice{}, votes: map[int]uint8{}, recipes: s.recipes, answered: s.live.Answered}
	done = s.stats.start(phaseRead)
	s.stats.planRead(len(plan.Hypotheses))
	gaps, stop, err := stage.run(ctx, plan, rs, findings)
	done()
	if err != nil {
		return scanResult{}, err
	}
	if stop != "" {
		s.live.StopAt(stopWords(stop))
	}
	labelStability(findings, rs.res.Sinks, stage.votes, 1+len(s.reruns))
	note := st.readNote(len(plan.Hypotheses))
	s.stats.setReadNote(note)
	return scanResult{findings: findings, gaps: append(rs.gaps, gaps...), stop: stop, planned: true, slices: stage.kept, readNote: note, readTier: st.readTier()}, nil
}

// rejectedScan fails the scan closed when the planner refuses its input
// (planner.ErrInput, such as a graph over its 2^20 cap): nothing is
// evaluated, every sink is listed, and the run ends incomplete.
func rejectedScan(findings []report.Finding, gaps []report.NotEvaluated) scanResult {
	for i := range findings {
		findings[i].Reason = reasonPlannerRejected
	}
	return scanResult{findings: findings, gaps: gaps, stop: reasonPlannerRejected}
}

// planBudget gives the planner the run's token budget (leftBudget lowers
// it to what the run has left, #544) and what one
// hypothesis spends at the tier: gateway.CallTokens of the tier's largest
// prompt and slice and the whole reply, once per --stability sample, since
// every sample asks it (ADR 0024).
//
// For an HTTP model that is an estimate of what the gateway settles a step
// to (4.5 bytes per token), not what it reserves: the gateway reserves
// every request byte as a token and the reply cap, then replaces that with
// the tokens the provider reports (#520). Reserving bytes here planned
// about a quarter of the sinks the budget pays for, and fewer at tier L
// than at M. A model CLI is planned at the gateway's own rule for its
// pricing (modelPricing): with no usage on stdout, its charge, a token per
// byte plus gateway.CommandOverheadTokens (#488), which is also what it
// reserves; with a usage envelope, what it settles to, the bytes at the
// ratio plus that overhead (#561). The gateway stays the hard cap: when
// real spend runs ahead of this, it refuses the next call and the reader
// lists the rest as budget, the same reason and exit as a plan that
// skipped them.
func planBudget(maxTokens int, tier reader.Tier, samples int, pricing gateway.Pricing) planner.Budget {
	call, err := reader.CallTokens(tier)
	if err != nil {
		return planner.Budget{} // zero StepTokens: Build refuses it (fails closed)
	}
	tokens := uint32(0)
	if maxTokens > 0 {
		tokens = uint32(min(uint64(maxTokens), math.MaxUint32)) //nolint:gosec // G115: clamped to the uint32 range
	}
	step := gateway.CallTokens(pricing, call, replyTokens) * min(max(samples, 1), maxStability)
	return planner.Budget{Tokens: tokens, StepTokens: uint32(step)} //nolint:gosec // G115: tens of thousands, times at most maxStability
}
