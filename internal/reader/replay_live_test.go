package reader

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/gateway/gatewaytest"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/state"
)

// LiveTierEnv names the tier a live recording covers, S when unset: the
// pinned qwen2.5-coder:1.5b of the live-record workflow lands at S and is
// unfit (ADR 0036), so it can honestly answer only the tier-S prompt; M
// and L are recorded from a model that calibrates there (#385).
const LiveTierEnv = "CREEP_LIVE_TIER"

// liveTier is the tier the environment names, S by default.
func liveTier(t *testing.T) Tier {
	t.Helper()
	switch v := os.Getenv(LiveTierEnv); v {
	case "", string(TierS):
		return TierS
	case string(TierM), string(TierL):
		return Tier(v)
	default:
		t.Fatalf("%s=%q: want S, M or L", LiveTierEnv, v)
		return ""
	}
}

const liveNote = "Recorded live from the pinned Ollama model by .github/workflows/live-record.yml through the gateway (egress.log, redaction); " +
	"reply bodies normalized by gatewaytest.Normalize (message content byte for byte, no response ID). " +
	"Outcomes are what the model answered, not expected.json: the model is unfit (ADR 0036)." + liveVaries

// localNote is liveNote for a run no workflow made (CREEP_LIVE_RUN unset),
// as tier S of noRequestSet (ADR 0051).
const localNote = "Recorded live on the maintainer's machine from a local Ollama model through the gateway (egress.log, redaction); no workflow run ties it to the model, so the review of the committed diff is the check. " +
	"Reply bodies normalized by gatewaytest.Normalize (message content byte for byte, no response ID). " +
	"Outcomes are what the model answered, not expected.json: the model is unfit (ADR 0036)." + liveVaries

// liveVaries is said in every live header: a rerun answers differently.
const liveVaries = " Live replies vary between runs of the same pinned model: the committed run is the reviewed one."

const synthesizedNote = "Synthesized from expected.json by synthesizedReply, not a model's judgement: no model that calibrates at this tier has been recorded (#356)."

func (s caseSet) provenancePath(tier Tier) string {
	return filepath.Join(s.replay, strings.ToLower(string(tier)), "provenance.json")
}

func tierProvenance(t *testing.T, s caseSet, tier Tier) gatewaytest.Provenance {
	t.Helper()
	p, err := gatewaytest.ReadProvenance(s.provenancePath(tier))
	if err != nil {
		t.Fatal(err)
	}
	if p.Tier != string(tier) || (p.Synthesized && p.Model != replayModelName) {
		t.Fatalf("provenance of tier %s names tier %s, model %q", tier, p.Tier, p.Model)
	}
	return p
}

// writeSynthesizedProvenance is the header -update writes for a tier it
// synthesized.
func writeSynthesizedProvenance(t *testing.T, tier Tier) {
	t.Helper()
	p := gatewaytest.SynthesizedProvenance(replayModelName, string(tier), synthesizedNote)
	if err := gatewaytest.WriteProvenance(appSet.provenancePath(tier), p); err != nil {
		t.Fatal(err)
	}
}

// recordLiveTier records every case of set at tier from the live model,
// replacing the tier's recordings, and writes the header with what it
// answered.
func recordLiveTier(t *testing.T, set caseSet, tier Tier, live gatewaytest.LiveSettings) {
	newClient, send, note := liveRecorder(t, live)
	outcomes := map[string]string{}
	for _, c := range set.cases {
		dir := set.fixtureDir(tier, c.app)
		if err := os.RemoveAll(filepath.Join(dir, "cache")); err != nil {
			t.Fatal(err)
		}
		store := openStore(t, dir, fixtureSecret)
		maps.Copy(outcomes, liveOutcomes(t, store, state.ModeRecord, tier, c, newClient, send))
	}
	logAgreement(t, tier, outcomes)
	p := gatewaytest.LiveProvenance(live, string(tier), note, outcomes)
	if err := gatewaytest.WriteProvenance(set.provenancePath(tier), p); err != nil {
		t.Fatal(err)
	}
}

// testLiveSet replays each tier of a set that is recorded live only, or,
// with -update and a live model, records the tier the environment names.
func testLiveSet(t *testing.T, set caseSet, live gatewaytest.LiveSettings, recording bool) {
	for _, tier := range set.tiers {
		t.Run(string(tier), func(t *testing.T) {
			if *update && recording {
				if tier == liveTier(t) {
					recordLiveTier(t, set, tier, live)
				}
				return
			}
			p := tierProvenance(t, set, tier)
			if p.Synthesized {
				t.Fatalf("tier %s of %s is synthesized: this set is recorded live only", tier, set.replay)
			}
			replayLiveTier(t, set, tier, p)
		})
	}
}

// replayLiveTier replays every case of set at a live tier, offline, and
// requires exactly the outcomes the recording header holds.
func replayLiveTier(t *testing.T, set caseSet, tier Tier, p gatewaytest.Provenance) {
	refuse := func(context.Context, gateway.Call) (*gateway.Reply, error) {
		return nil, errors.New("replay must not call the model")
	}
	newClient := replayClientFor(p)
	got := map[string]string{}
	for _, c := range set.cases {
		store := openStore(t, copyFixtures(t, set.fixtureDir(tier, c.app)), fixtureSecret)
		maps.Copy(got, liveOutcomes(t, store, state.ModeReplay, tier, c, newClient, refuse))
		if n := len(cacheFiles(t, set.fixtureDir(tier, c.app))); n != len(c.hyps) {
			t.Fatalf("%s: %d fixture files for %d hypotheses", c.app, n, len(c.hyps))
		}
	}
	if !maps.Equal(got, p.Outcomes) {
		t.Fatalf("live tier %s replays to\n%v\nthe header recorded\n%v", tier, got, p.Outcomes)
	}
	logAgreement(t, tier, got)
}

// liveOutcomes evaluates both variants of c and returns each hypothesis's
// outcome, each call through a client newClient builds. A store or send
// failure fails the test: only the model's own answer, valid or not, is an
// outcome.
func liveOutcomes(t *testing.T, store *state.Store, mode state.Mode, tier Tier, c appCase, newClient clientMaker, live models.SendFunc) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, variant := range []string{variantVulnerable, variantSafe} {
		cut, byID, err := sliceVariant(tier, c, variant)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range cut {
			var failed error
			client, err := newClient(liveStoreSend(store, mode, live, &failed))
			if err != nil {
				t.Fatal(err)
			}
			sig, err := Evaluate(context.Background(), client, tier, s)
			if failed != nil {
				t.Fatalf("%s %s: %v", c.app, variant, failed)
			}
			out[byID[s.Hypothesis].key(c.app)] = outcomeOf(sig, err)
		}
	}
	return out
}

// liveStoreSend is storeSend with the live model behind it: a recording
// answers each call from live, a replay from the store alone. failed
// keeps the store's or the model's error.
func liveStoreSend(store *state.Store, mode state.Mode, live models.SendFunc, failed *error) models.SendFunc {
	return func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
		body, err := store.Respond(mode, replayKey(c), func() ([]byte, error) {
			r, err := live(ctx, c)
			if err != nil {
				return nil, err
			}
			return r.Body, nil
		})
		if err != nil {
			*failed = err
			return nil, err
		}
		return &gateway.Reply{ID: "replay", Status: 200, Body: body}, nil
	}
}

func (h appHypothesis) key(app string) string {
	return fmt.Sprintf("%s/%s/%s %s", app, h.variant, h.class, h.route)
}

var verdictNames = map[Verdict]string{
	VerdictInconclusive: answerInconclusive, VerdictNotVulnerable: answerNotVulnerable, VerdictVulnerable: answerVulnerable,
}

// outcomeOf names a verdict with its evidence and confidence, or the kind
// of answer the reader refused.
func outcomeOf(sig Signal, err error) string {
	switch {
	case errors.Is(err, ErrEvidence):
		return "refused: evidence outside the slice"
	case err != nil:
		return "refused: invalid answer"
	}
	var lines []string
	for _, r := range sig.Evidence {
		lines = append(lines, fmt.Sprintf("%d-%d", r.Start, r.End))
	}
	return fmt.Sprintf("%s lines [%s] confidence %d", verdictNames[sig.Verdict], strings.Join(lines, " "), sig.Confidence)
}

// logAgreement logs how many outcomes match what expected.json implies:
// information about the model, never a failure.
func logAgreement(t *testing.T, tier Tier, outcomes map[string]string) {
	t.Helper()
	agree := 0
	for key, o := range outcomes {
		vulnerable := strings.Contains(key, "/"+variantVulnerable+"/")
		if (vulnerable && strings.HasPrefix(o, answerVulnerable)) || (!vulnerable && strings.HasPrefix(o, answerNotVulnerable)) {
			agree++
		}
	}
	t.Logf("tier %s: %d of %d live verdicts agree with expected.json", tier, agree, len(outcomes))
}

// No committed reply holds an endpoint, a key, a provider response ID or a
// routing field (#356), and every tier says whether it is live.
func TestReplayFixturesHoldNoProviderData(t *testing.T) {
	for _, set := range []caseSet{appSet, corpusSet, slicingSet, noRequestSet} {
		for _, tier := range set.tiers {
			checkTierRecordings(t, set, tier)
		}
	}
}

// Everything under a set's root belongs to a case, so an app that is
// renamed or removed cannot leave replies behind that no test replays or
// checks, and no other file hides among the recordings.
func TestNoOrphanRecordings(t *testing.T) {
	for _, set := range []caseSet{appSet, corpusSet, slicingSet, noRequestSet} {
		for _, name := range orphanRecordings(t, set) {
			t.Errorf("%s: no case accounts for %s", set.replay, name)
		}
	}
}

// orphanRecordings lists what set's root holds that owns refuses, a refused
// directory once. corpusSet's root lies inside appSet's and is its own.
func orphanRecordings(t *testing.T, set caseSet) []string {
	t.Helper()
	var orphans []string
	err := fs.WalkDir(os.DirFS(set.replay), ".", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil || name == ".":
			return err
		case d.IsDir() && path.Join(set.replay, name) == corpusDir:
			return fs.SkipDir
		case set.owns(strings.Split(name, "/"), d.IsDir()):
			return nil
		}
		orphans = append(orphans, name)
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return orphans
}

// owns reports whether the path parts, under s's root, are part of its
// layout: <tier>/provenance.json and <tier>/<app>/cache/*.json, plus the
// .gitignore the state store writes beside a cache it records.
func (s caseSet) owns(parts []string, dir bool) bool {
	if !slices.ContainsFunc(s.tiers, func(t Tier) bool { return strings.ToLower(string(t)) == parts[0] }) {
		return false
	}
	if len(parts) == 1 {
		return dir
	}
	if len(parts) == 2 && !dir {
		return parts[1] == "provenance.json"
	}
	if !slices.ContainsFunc(s.cases, func(c appCase) bool { return c.app == parts[1] }) {
		return false
	}
	switch len(parts) {
	case 2:
		return true
	case 3:
		return dir && parts[2] == "cache" || !dir && parts[2] == ".gitignore"
	default:
		return len(parts) == 4 && !dir && path.Ext(parts[3]) == ".json"
	}
}

func TestOrphanRecordings(t *testing.T) {
	tests := []struct {
		name  string
		extra string // a file added to a complete layout, "" for none
		want  []string
	}{
		{"complete layout", "", nil},
		{"the store's own .gitignore", "m/kept/.gitignore", nil},
		{"directory of a removed app", "m/removed/cache/a.json", []string{"m/removed"}},
		{"name that only extends a case's", "m/kept-old/cache/a.json", []string{"m/kept-old"}},
		{"file named as a case", "l/kept", []string{"l/kept"}},
		{"stray file in a tier", "m/reply.json", []string{"m/reply.json"}},
		{"file beside a cache", "m/kept/notes.txt", []string{"m/kept/notes.txt"}},
		{"other directory beside a cache", "m/kept/old/a.json", []string{"m/kept/old"}},
		{"file in a cache that is no recording", "m/kept/cache/a.json.bak", []string{"m/kept/cache/a.json.bak"}},
		{"directory in a cache", "m/kept/cache/old/a.json", []string{"m/kept/cache/old"}},
		{"file at the root", "provenance.json", []string{"provenance.json"}},
		{"tier the set does not have", "s/kept/cache/a.json", []string{"s"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			set := caseSet{replay: t.TempDir(), tiers: []Tier{TierM, TierL}, cases: []appCase{{app: "kept"}}}
			for _, f := range []string{"m/provenance.json", "l/provenance.json", "m/kept/cache/b.json", tt.extra} {
				if f == "" {
					continue
				}
				if err := os.MkdirAll(filepath.Join(set.replay, path.Dir(f)), 0o700); err != nil {
					t.Fatal(err)
				}
				writeAt("", f)(t, set.replay)
			}
			if got := orphanRecordings(t, set); !slices.Equal(got, tt.want) {
				t.Fatalf("orphanRecordings = %v, want %v", got, tt.want)
			}
		})
	}
}

func checkTierRecordings(t *testing.T, set caseSet, tier Tier) {
	t.Helper()
	check := gatewaytest.CheckStoreRecording
	if p := tierProvenance(t, set, tier); p.Contract == gatewaytest.ContractCommand {
		check = func(path string) error { return gatewaytest.CheckCommandStoreRecording(path, p.Envelope) }
	}
	for _, c := range set.cases {
		dir := set.fixtureDir(tier, c.app)
		for _, name := range cacheFiles(t, dir) {
			if err := check(filepath.Join(dir, "cache", name)); err != nil {
				t.Errorf("%s %s: %v", dir, name, err)
			}
		}
	}
}
