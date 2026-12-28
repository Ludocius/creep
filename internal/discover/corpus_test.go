package discover

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// synthesizedAppNames are the testdata apps whose discovery fixture is
// synthesized from expected.json: it pins the replay path (ADR 0017 allows
// that in unit tests only). No other app may join them: a new app is
// recorded from a real model, in liveSmallApps (#782).
var synthesizedAppNames = []string{"express", "fastapi", "flask", "flaskpg"}

// synthesizedApps are the testdata apps in synthesizedAppNames.
func synthesizedApps(t *testing.T) []testApp {
	t.Helper()
	apps := slices.DeleteFunc(testApps(t), func(a testApp) bool { return !slices.Contains(synthesizedAppNames, a.name) })
	if len(apps) != len(synthesizedAppNames) {
		t.Fatalf("%d of the apps %v exist", len(apps), synthesizedAppNames)
	}
	return apps
}

// TestEveryAppHasAReplayFixture keeps the two lists honest: every testdata
// app has a synthesized or a live fixture, and no live fixture is left
// behind by an app that no test replays.
func TestEveryAppHasAReplayFixture(t *testing.T) {
	for _, a := range testApps(t) {
		if !slices.Contains(synthesizedAppNames, a.name) && !slices.Contains(liveSmallApps, a.name) {
			t.Errorf("%s has no replay fixture: add it to liveSmallApps and dispatch live-record.yml", a.name)
		}
	}
	dirs, err := os.ReadDir(liveSmallDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dirs {
		if !slices.Contains(liveSmallApps, d.Name()) {
			t.Errorf("%s is replayed by no test", filepath.Join(liveSmallDir, d.Name()))
		}
	}
}
