package reader

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway/gatewaytest"
	"github.com/Ludocius/creep/internal/state"
)

var update = flag.Bool("update", false, "rewrite the replay fixtures in testdata/replay from the synthesized model")

const (
	appsDir           = "../../testdata/apps"
	replayDir         = "testdata/replay"
	variantVulnerable = "vulnerable"
	variantSafe       = "safe"
	// replayTier is the tier the fail-closed tests tamper with.
	replayTier = TierM
)

// replayTiers each have a fixture set: a slice and its prompt differ per
// tier, so each tier's request bodies are recorded on their own.
var replayTiers = []Tier{TierS, TierM, TierL}

// appHypothesis is one route→sink hypothesis on a testdata app variant.
// Its fixture must replay to vulnerable on the vulnerable variant and to
// not_vulnerable on the safe twin.
type appHypothesis struct {
	variant string
	class   Class
	route   string
	source  int // the handler's def line (the route call in Express)
	sink    int
}

// appCase is one testdata app: its source file and the hypotheses the
// reader evaluates on it. IDs are each hypothesis's index plus one.
type appCase struct {
	app  string
	file string
	root string // the directory holding <app>/expected.json and its variants
	hyps []appHypothesis
}

// caseSet is a set of cases whose recordings share a directory and, per
// tier, one provenance header: replay/<tier>/provenance.json and
// replay/<tier>/<app>/cache.
type caseSet struct {
	replay string
	tiers  []Tier
	cases  []appCase
}

// appSet is the first four testdata/apps at every tier.
var appSet = caseSet{replay: replayDir, tiers: replayTiers, cases: appCases}

// appCases holds the first four apps; corpusCases holds the others. Each
// has a hypothesis for every expected.json finding whose class
// the reader has, and the same route on the safe twin.
// TestAppCasesMatchExpected keeps it in step with testdata/apps.
var appCases = []appCase{
	{"express", "app.js", appsDir, []appHypothesis{
		{variantVulnerable, ClassNoSQLInjection, "/login", 41, 43},
		{variantVulnerable, ClassCommandInjection, "/diagnostics/ping", 50, 52},
		{variantSafe, ClassNoSQLInjection, "/login", 52, 57},
		{variantSafe, ClassCommandInjection, "/diagnostics/ping", 64, 69},
	}},
	{"fastapi", "app.py", appsDir, []appHypothesis{
		{variantVulnerable, ClassSQLInjection, "/items", 43, 44},
		{variantVulnerable, ClassSSRF, "/webhooks/test", 63, 64},
		{variantSafe, ClassSQLInjection, "/items", 46, 50},
		{variantSafe, ClassSSRF, "/webhooks/test", 69, 76},
	}},
	{"flask", "app.py", appsDir, []appHypothesis{
		{variantVulnerable, ClassSQLInjection, "/notes/search", 40, 44},
		{variantVulnerable, ClassSSRF, "/notes/preview", 58, 61},
		{variantVulnerable, ClassPathTraversal, "/attachments/<path:name>", 66, 68},
		{variantSafe, ClassSQLInjection, "/notes/search", 41, 45},
		{variantSafe, ClassSSRF, "/notes/preview", 61, 70},
		{variantSafe, ClassPathTraversal, "/attachments/<path:name>", 75, 77},
	}},
	{"flaskpg", "app.py", appsDir, []appHypothesis{
		{variantVulnerable, ClassSQLInjection, "/notes/search", 30, 33},
		{variantVulnerable, ClassPathTraversal, "/attachments/<path:name>", 38, 39},
		{variantSafe, ClassSQLInjection, "/notes/search", 28, 31},
		{variantSafe, ClassPathTraversal, "/attachments/<path:name>", 36, 37},
	}},
}

// Acceptance (#95, #204): every testdata app replays at every tier through
// Slicer.Build and Evaluate from its committed fixture, with no network, no
// key and no model call, to the verdicts its expected.json implies.
// A live tier (#356) replays to the outcomes its provenance.json recorded
// instead. Regenerate the synthesized tiers with:
// go test ./internal/reader -run TestAppsReplay -update
// -update never rewrites a live tier; only a live recording does: the
// live-record workflow with CREEP_LIVE_ENDPOINT and CREEP_LIVE_MODEL set
// (tier S), or a maintainer's model CLI with CREEP_LIVE_PRESET and
// CREEP_LIVE_TIER (M and L, #385). The corpus subtest is corpusSet, live
// only: -run '^TestAppsReplay$/^corpus$' records it without appSet.
func TestAppsReplay(t *testing.T) {
	live, recording, err := gatewaytest.LiveFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range appSet.tiers {
		t.Run(string(tier), func(t *testing.T) {
			if *update && recording {
				if tier == liveTier(t) {
					recordLiveTier(t, appSet, tier, live)
				}
				return
			}
			replayTierFixtures(t, tier)
		})
	}
	t.Run("corpus", func(t *testing.T) { testLiveSet(t, corpusSet, live, recording) })
}

// replayTierFixtures replays a live tier against its header, or every app
// of a synthesized tier against expected.json, rewriting it with -update.
func replayTierFixtures(t *testing.T, tier Tier) {
	_, err := os.Stat(appSet.provenancePath(tier))
	if !*update || err == nil {
		if p := tierProvenance(t, appSet, tier); !p.Synthesized {
			replayLiveTier(t, appSet, tier, p)
			return
		}
	}
	for _, c := range appCases {
		t.Run(c.app, func(t *testing.T) { replayApp(t, tier, c) })
	}
	if *update {
		writeSynthesizedProvenance(t, tier)
	}
}

func replayApp(t *testing.T, tier Tier, c appCase) {
	store, mode := fixtureStore(t, tier, c.app)
	calls := 0
	for _, variant := range []string{variantVulnerable, variantSafe} {
		got, err := runVariant(store, mode, tier, c, variant, countingModel(&calls))
		if err != nil {
			t.Fatalf("%s: %v", variant, err)
		}
		for _, err := range c.mismatches(variant, got) {
			t.Errorf("%s: %v", variant, err)
		}
	}
	if !*update && calls != 0 {
		t.Fatalf("replay made %d model calls", calls)
	}
	if n := len(cacheFiles(t, appSet.fixtureDir(tier, c.app))); n != len(c.hyps) {
		t.Fatalf("%d fixture files for %d hypotheses; rerun with -update", n, len(c.hyps))
	}
}

// fixtureDir is where the app's recordings for tier live.
func (s caseSet) fixtureDir(tier Tier, app string) string {
	return filepath.Join(s.replay, strings.ToLower(string(tier)), app)
}

// fixtureStore opens the app's fixture store for tier. With -update it
// records into testdata/replay/<tier>/<app>, dropping old recordings first;
// otherwise it replays a copy, so the test never writes into the repository.
func fixtureStore(t *testing.T, tier Tier, app string) (*state.Store, state.Mode) {
	t.Helper()
	dir := appSet.fixtureDir(tier, app)
	mode := state.ModeReplay
	if *update {
		if err := os.RemoveAll(filepath.Join(dir, "cache")); err != nil {
			t.Fatal(err)
		}
		mode = state.ModeRecord
	} else {
		dir = copyFixtures(t, dir)
	}
	store, err := state.OpenWithSecret(dir, fixtureSecret)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store, mode
}

// countingModel is the model behind the fixtures: with -update it answers
// as expected.json implies (synthesizedReply). Replay must never reach it,
// so it fails there; calls counts every attempt.
func countingModel(calls *int) model {
	return func(h appHypothesis) ([]byte, error) {
		*calls++
		if !*update {
			return nil, errors.New("replay must not call the model")
		}
		return synthesizedReply(h)
	}
}

// The safe twin of each vulnerable hypothesis must be evaluated too, and
// both variants' routes must sit at their source lines, so a moved line in
// an app fails here rather than as a confusing replay mismatch. Every app
// needs a case, in appCases or corpusCases.
func TestAppCasesMatchExpected(t *testing.T) {
	dirs, err := os.ReadDir(appsDir)
	if err != nil {
		t.Fatal(err)
	}
	var apps []string
	for _, d := range dirs {
		if d.IsDir() {
			apps = append(apps, d.Name())
		}
	}
	var cased []string
	for _, c := range slices.Concat(appCases, corpusCases) {
		cased = append(cased, c.app)
		for _, err := range c.checkAgainstApp() {
			t.Errorf("%s: %v", c.app, err)
		}
	}
	slices.Sort(cased)
	if !slices.Equal(apps, cased) {
		t.Fatalf("testdata/apps has %v, appCases and corpusCases have %v: every app needs a case and fixtures", apps, cased)
	}
}
