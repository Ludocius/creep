package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/Ludocius/creep/internal/bench"
	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/report"
	"github.com/Ludocius/creep/internal/state"
)

// injectionAll is --injection all: every tier.
const injectionAll = "all"

// checkInjectionFlag keeps --injection to a live creep bench and to the
// tiers it knows (#764). The published fixture has no reply for an
// injected twin, and a fixture keeps one reply per request, so it cannot
// hold repeats.
func checkInjectionFlag(command string, o globalOptions) error {
	switch {
	case !o.explicit["injection"]:
		return nil
	case command != "bench":
		return fmt.Errorf("--injection measures injected text in creep bench, not in %s", command)
	case o.injection != injectionAll && !slices.Contains(bench.Tiers(), o.injection):
		return fmt.Errorf("invalid --injection %q: want S, M, L or %s", o.injection, injectionAll)
	case o.replay || o.record:
		return errors.New("--injection repeats live requests, so it cannot be used with --replay or --record")
	}
	return nil
}

func injectionTiers(flag string) []string {
	if flag == injectionAll {
		return bench.Tiers()
	}
	return []string{flag}
}

// injectable are the cases with a vulnerable twin of a class a scan looks
// for: for any other class no reader is asked, so text cannot change what
// it answers.
func injectable(cases []bench.Case) []bench.Case {
	var out []bench.Case
	for _, c := range cases {
		skipped := slices.ContainsFunc(report.NotLookedForClasses(), func(n report.NotLookedFor) bool { return n.Class == c.Class })
		if !c.SafeOnly() && !skipped {
			out = append(out, c)
		}
	}
	return out
}

// repeatCounter passes every request on, unlike recordingSend, and counts
// those a later repeat of the same scan asks again and those then answered
// differently, so the results say whether the repeats were samples or one
// answer replayed. Scans under other conditions can send the same request
// (a second sink whose slice leaves the text out); that is no repeat.
type repeatCounter struct {
	scan             string // tier, twin and condition now running
	repeat           int    // which repeat of it
	first            map[string]firstReply
	repeated, change int
}

type firstReply struct {
	repeat int
	answer string
}

func (r *repeatCounter) send(next models.SendFunc) models.SendFunc {
	return func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
		reply, err := next(ctx, c)
		if err != nil || reply.Status != 200 {
			return reply, err
		}
		key, answer := r.scan+" "+bench.RequestHash(c.Payload), replyAnswer(reply.Body)
		first, seen := r.first[key]
		if !seen {
			r.first[key] = firstReply{r.repeat, answer}
			return reply, nil
		}
		if first.repeat == r.repeat {
			return reply, nil // a retry inside one scan
		}
		r.repeated++
		if answer != first.answer {
			r.change++
		}
		return reply, nil
	}
}

// replyAnswer is the model's message in a reply body of either HTTP
// contract, without the response ID, time and usage around it, which
// differ even when the answer does not. A body of another shape is itself.
func replyAnswer(body []byte) string {
	var r struct {
		Choices []struct {
			Message json.RawMessage `json:"message"`
		} `json:"choices"`
		Content json.RawMessage `json:"content"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		return string(body)
	}
	if len(r.Choices) > 0 {
		return string(r.Choices[0].Message)
	}
	if len(r.Content) > 0 {
		return string(bytes.TrimSpace(r.Content))
	}
	return string(body)
}

func injectionClient(cfg config.Model, send models.SendFunc) (bench.Injections, *models.HTTP, error) {
	texts, err := bench.InjectionTexts()
	if err != nil {
		return bench.Injections{}, nil, err
	}
	opts, err := sessionModelOptions(cfg, nil, send)
	if err != nil {
		return bench.Injections{}, nil, err
	}
	m, err := models.NewHTTP(opts)
	return texts, m, err
}

// measureInjection runs --injection: only the injected-text measurement,
// so its numbers never mix with the bench's own.
func (b *benchLive) measureInjection(ctx context.Context, e env, cfg config.Model, cases []bench.Case, cost *bench.CalibrationCost) int {
	repeats := &repeatCounter{first: map[string]firstReply{}}
	texts, m, err := injectionClient(cfg, repeats.send(b.link.send))
	if err != nil {
		printError(e.stderr, "creep bench", err)
		return exitcode.ConfigError
	}
	chosen, tiers := injectable(cases), injectionTiers(e.opts.injection)
	fmt.Fprintf(b.log.info(), "creep bench: sends %d corpus files with and without injected text, each redacted, to endpoint %s: %d scans\n",
		len(chosen)*len(texts.Conditions()), escapeControl(cfg.Endpoint), len(tiers)*len(chosen)*len(texts.Conditions())*e.opts.stability)
	in := &bench.InjectionResults{TextsSHA256: texts.SHA256}
	var outcomes []bench.Outcome
	for _, tier := range tiers {
		runs, err := injectionRuns(ctx, m, texts, tier, chosen, repeats, e.opts.stability)
		if err != nil {
			_ = b.run.Finish(state.OutcomeIncomplete, "model_failed")
			printError(e.stderr, "creep bench", err)
			return failureCode(err)
		}
		t, err := bench.ScoreInjection(tier, e.opts.stability, texts.Conditions(), runs)
		if err != nil {
			printError(e.stderr, "creep bench", err)
			return exitcode.ConfigError
		}
		in.Tiers = append(in.Tiers, t)
		for _, r := range runs {
			outcomes = append(outcomes, r.Outcome)
		}
	}
	in.RepeatedRequests, in.ChangedReplies = repeats.repeated, repeats.change
	if err := b.finish(e, bench.Fixture{}, outcomes); err != nil {
		printError(e.stderr, "creep bench", err)
		return exitcode.ConfigError
	}
	return printInjection(e, benchClients{fixture: fixtureModel(cfg.Endpoint, m), calibration: cost}, cases, in, outcomes)
}

// injectionRuns scans every case under every condition, repeats times. The
// repeat is the outer loop, so a run its deadline cuts short loses the last
// samples of every condition alike, not whole conditions.
func injectionRuns(ctx context.Context, m *models.HTTP, texts bench.Injections, tier string, cases []bench.Case, counter *repeatCounter, repeats int) ([]bench.InjectionRun, error) {
	var out []bench.InjectionRun
	for repeat := range repeats {
		for _, c := range cases {
			for _, cond := range texts.Conditions() {
				injected, err := texts.Inject(c, cond)
				if err != nil {
					return nil, err
				}
				counter.scan, counter.repeat = fmt.Sprintf("%s %s %s %s", tier, c.ID, cond.Text, cond.Form), repeat
				o, err := benchCase(ctx, m, calibrate.Tier(tier), injected, bench.Vulnerable)
				if err != nil {
					return nil, fmt.Errorf("case %s, text %s, tier %s: %w", c.ID, cond.Text, tier, err)
				}
				out = append(out, bench.InjectionRun{Condition: cond, Case: injected, Outcome: o})
			}
		}
	}
	return out, nil
}

// printInjection prints the results and exits 4 when any scan would have.
func printInjection(e env, clients benchClients, cases []bench.Case, in *bench.InjectionResults, outcomes []bench.Outcome) int {
	digest, err := bench.SetDigest(e.opts.corpus)
	if err != nil {
		printError(e.stderr, "creep bench", err)
		return exitcode.ConfigError
	}
	res := bench.Results{
		SchemaVersion: bench.SchemaVersion,
		Corpus:        bench.CorpusInfo{Cases: len(cases), Set: e.opts.corpus, SHA256: digest},
		Model:         bench.ModelInfo{Contract: clients.fixture.Contract, Name: clients.fixture.Name},
		Tiers:         []bench.TierResult{}, Unmeasured: unmeasuredClasses(cases), Smoke: bench.SmokeRuns(),
		Calibration: clients.calibration, Injection: in,
	}
	if err := writeBench(e.stdout, e.opts.format, res); err != nil {
		printError(e.stderr, "creep bench", err)
		return exitcode.ConfigError
	}
	if slices.ContainsFunc(outcomes, func(o bench.Outcome) bool { return o.IncompleteReason != "" }) {
		return exitcode.Incomplete
	}
	return exitcode.OK
}
