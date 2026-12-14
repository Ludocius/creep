package reader

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

// Every slicing case matches its expected.json, sits at its lines and
// holds only its source files, and every directory under slicingDir but
// replay has a case.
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
		for _, err := range checkCaseLayout(filepath.Join(slicingDir, c.app), c.file) {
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

// slicingVariants are the folders a slicing case holds besides expected.json.
var slicingVariants = []string{variantSafe, variantVulnerable}

// checkCaseLayout requires a slicing case to hold exactly expected.json and
// its two variant folders, each holding exactly the regular file file: a
// Dockerfile, script, manifest or link added later fails, so the case stays
// data nothing builds or runs (#505 audit A2).
func checkCaseLayout(dir, file string) []error {
	errs := checkEntries(dir, map[string]bool{"expected.json": false, variantSafe: true, variantVulnerable: true})
	for _, v := range slicingVariants {
		errs = append(errs, checkEntries(filepath.Join(dir, v), map[string]bool{file: false})...)
	}
	return errs
}

// checkEntries requires dir to hold exactly the names in want, each a
// directory when want says true and a regular file otherwise.
func checkEntries(dir string, want map[string]bool) []error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []error{err}
	}
	var errs []error
	seen := map[string]bool{}
	for _, e := range entries {
		isDir, ok := want[e.Name()]
		switch {
		case !ok:
			errs = append(errs, fmt.Errorf("%s: unexpected entry %q", dir, e.Name()))
		case isDir != e.IsDir() || (!isDir && !e.Type().IsRegular()):
			errs = append(errs, fmt.Errorf("%s: %q has the wrong type %v", dir, e.Name(), e.Type()))
		}
		seen[e.Name()] = true
	}
	for name := range want {
		if !seen[name] {
			errs = append(errs, fmt.Errorf("%s: missing %q", dir, name))
		}
	}
	return errs
}

// The layout check refuses each way a slicing case could become something
// that builds or runs, and accepts the committed shape.
func TestCheckCaseLayout(t *testing.T) {
	const file = "PreviewController.kt"
	tests := []struct {
		name   string
		mutate func(t *testing.T, dir string)
		ok     bool
	}{
		{"committed shape", func(*testing.T, string) {}, true},
		{"Dockerfile in a variant", writeAt(variantVulnerable, "Dockerfile"), false},
		{"script in a variant", writeAt(variantSafe, "run.sh"), false},
		{"build manifest at the case root", writeAt("", "build.gradle.kts"), false},
		{"second source file", writeAt(variantSafe, "Other.kt"), false},
		{"folder in a variant", func(t *testing.T, dir string) { mkdir(t, filepath.Join(dir, variantSafe, "gradle")) }, false},
		{"source file missing", func(t *testing.T, dir string) { remove(t, filepath.Join(dir, variantVulnerable, file)) }, false},
		{"source file is a folder", func(t *testing.T, dir string) {
			remove(t, filepath.Join(dir, variantSafe, file))
			mkdir(t, filepath.Join(dir, variantSafe, file))
		}, false},
		{"expected.json missing", func(t *testing.T, dir string) { remove(t, filepath.Join(dir, "expected.json")) }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			writeAt("", "expected.json")(t, dir)
			for _, v := range slicingVariants {
				mkdir(t, filepath.Join(dir, v))
				writeAt(v, file)(t, dir)
			}
			tt.mutate(t, dir)
			if errs := checkCaseLayout(dir, file); (len(errs) == 0) != tt.ok {
				t.Fatalf("checkCaseLayout = %v, want ok %t", errs, tt.ok)
			}
		})
	}
}

func writeAt(sub, name string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, sub, name), []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}

func remove(t *testing.T, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
