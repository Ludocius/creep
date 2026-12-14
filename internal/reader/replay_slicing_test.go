package reader

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/gateway/gatewaytest"
	"github.com/Ludocius/creep/internal/state"
)

// slicingDir holds reader-only cases: code shapes the slicer must follow
// that testdata/apps, whose apps the sandbox runs, does not have. Each
// case has expected.json and its vulnerable and safe variants, as an app
// does, but no Dockerfile: nothing builds or runs it.
const slicingDir = "testdata/slicing"

// slicingCases are the reader-only cases. kotlin is the field shape of
// #480 (#505): a Spring handler whose parameters span lines and a
// RestTemplate.exchange call whose arguments do; the safe twin rejects
// any scheme but https and any host off an allowlist before the call.
var slicingCases = []appCase{
	{"kotlin", "PreviewController.kt", slicingDir, []appHypothesis{
		{variantVulnerable, ClassSSRF, "/preview", 19, 25},
		{variantSafe, ClassSSRF, "/preview", 22, 31},
	}},
}

// slicingSet is recorded only at M and L, from the Claude models the
// other M and L fixtures come from (ADR 0038 amendment), with its own
// header per tier, so recording it never rewrites testdata/apps' fixtures.
var slicingSet = caseSet{replay: slicingDir + "/replay", tiers: []Tier{TierM, TierL}, cases: slicingCases}

// Acceptance (#505): each slicing case replays offline at M and L to the
// outcomes its live header recorded, through Slicer.Build and Evaluate.
// Record a tier with the M and L command in doc.go and
// -run '^TestSlicingReplay$'; -update without the live variables only
// replays, and a tier with no header fails rather than being synthesized.
func TestSlicingReplay(t *testing.T) {
	live, recording, err := gatewaytest.LiveFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	for _, tier := range slicingSet.tiers {
		t.Run(string(tier), func(t *testing.T) {
			if *update && recording {
				if tier == liveTier(t) {
					recordLiveTier(t, slicingSet, tier, live)
				}
				return
			}
			p := tierProvenance(t, slicingSet, tier)
			if p.Synthesized {
				t.Fatalf("tier %s of %s is synthesized: slicing cases are recorded live only", tier, slicingDir)
			}
			replayLiveTier(t, slicingSet, tier, p)
		})
	}
}

// Every slicing case matches its expected.json and sits at its lines, and
// every directory under slicingDir but replay has a case.
func TestSlicingCasesMatchExpected(t *testing.T) {
	dirs, err := os.ReadDir(slicingDir)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, d := range dirs {
		if d.IsDir() && d.Name() != "replay" {
			found = append(found, d.Name())
		}
	}
	var cased []string
	for _, c := range slicingCases {
		cased = append(cased, c.app)
		for _, err := range c.checkAgainstApp() {
			t.Errorf("%s: %v", c.app, err)
		}
	}
	if !slices.Equal(found, cased) {
		t.Fatalf("%s has %v, slicingCases has %v", slicingDir, found, cased)
	}
}

// The Kotlin slices the recordings were made from show the handler's
// parameters, every argument of the sink call and, on the safe twin, the
// guard that rejects the URL: what #480 added and #505 measures. A slicer
// change that drops them fails here before it misses the recordings.
func TestKotlinCaseSlices(t *testing.T) {
	want := map[string][]LineRange{
		variantVulnerable: {{18, 22}, {24, 30}},
		variantSafe:       {{14, 14}, {21, 25}, {27, 29}, {31, 36}},
	}
	for _, tier := range slicingSet.tiers {
		for variant, shown := range want {
			t.Run(string(tier)+"/"+variant, func(t *testing.T) {
				cut, _, err := sliceVariant(tier, slicingCases[0], variant)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(cut[0].Shown, shown) || cut[0].Partial {
					t.Fatalf("Shown = %v, partial %v; want %v, false\n%s", cut[0].Shown, cut[0].Partial, shown, cut[0].Text)
				}
			})
		}
	}
}

// A committed slicing recording that is missing, edited, signed by another
// secret or replayed under another tier's prompt fails with the store's
// error and never reaches a model.
func TestSlicingReplayFailsClosed(t *testing.T) {
	removeFirst := func(t *testing.T, dir string) {
		t.Helper()
		if err := os.Remove(filepath.Join(dir, "cache", cacheFiles(t, dir)[0])); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name   string
		tamper func(*testing.T, string)
		secret []byte
		tier   Tier
		want   error
	}{
		{"committed recording", nil, fixtureSecret, TierM, nil},
		{"missing recording", removeFirst, fixtureSecret, TierM, state.ErrNotRecorded},
		{"edited response", editFixture(func(b []byte) []byte { b[len(b)/2] ^= 1; return b }), fixtureSecret, TierM, state.ErrCorrupt},
		{"signed with another secret", nil, bytes.Repeat([]byte{0xa5}, state.SecretBytes), TierM, state.ErrUnauthenticated},
		{"replayed under tier L's prompt", nil, fixtureSecret, TierL, state.ErrNotRecorded},
	}
	c := slicingCases[0]
	p := tierProvenance(t, slicingSet, TierM)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := copyFixtures(t, slicingSet.fixtureDir(TierM, c.app))
			if tt.tamper != nil {
				tt.tamper(t, dir)
			}
			err := replayCaseStore(t, openStore(t, dir, tt.secret), tt.tier, c, replayClientFor(p))
			if !errors.Is(err, tt.want) || (tt.want == nil && err != nil) {
				t.Fatalf("replay error = %v, want %v", err, tt.want)
			}
		})
	}
}

// replayCaseStore replays both variants of c from store and returns the
// first store error; the model behind it always refuses.
func replayCaseStore(t *testing.T, store *state.Store, tier Tier, c appCase, newClient clientMaker) error {
	t.Helper()
	refuse := func(context.Context, gateway.Call) (*gateway.Reply, error) {
		t.Error("replay called the model")
		return nil, errors.New("replay must not call the model")
	}
	for _, variant := range []string{variantVulnerable, variantSafe} {
		cut, _, err := sliceVariant(tier, c, variant)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range cut {
			var failed error
			client, err := newClient(liveStoreSend(store, state.ModeReplay, refuse, &failed))
			if err != nil {
				t.Fatal(err)
			}
			_, _ = Evaluate(context.Background(), client, tier, s)
			if failed != nil {
				return failed
			}
		}
	}
	return nil
}
