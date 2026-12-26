package discover

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// unrecordedApps are testdata apps with no replay fixture yet (#773). The
// discovery fixtures are synthesized from expected.json, which ADR 0017
// allows for unit tests only, and the corpus's new languages wait for a
// recording from a real model run instead. Until then they are scored by
// TestTripwireRecall, which needs no model and runs on every app, but not
// by the replay tests. An app leaves this set in the PR that commits its
// recording (#782); TestUnrecordedAppsHaveNoFixture fails until it does.
var unrecordedApps = []string{
	"go-notes", "php-notes", "java-notes", "ruby-notes", "csharp-notes", "ts-notes",
	"kotlin-notes", "rust-notes", "scala-notes", "elixir-notes",
}

// replayedApps are the testdata apps with a committed replay fixture.
func replayedApps(t *testing.T) []testApp {
	t.Helper()
	apps := slices.DeleteFunc(testApps(t), func(a testApp) bool { return slices.Contains(unrecordedApps, a.name) })
	if len(apps) == 0 {
		t.Fatal("no replayed testdata apps")
	}
	return apps
}

// TestUnrecordedAppsHaveNoFixture keeps unrecordedApps honest: each name is
// a real app, so a renamed or removed app cannot leave a stale entry, and
// none has a fixture, so a recorded app cannot stay out of the replay tests.
func TestUnrecordedAppsHaveNoFixture(t *testing.T) {
	var names []string
	for _, a := range testApps(t) {
		names = append(names, a.name)
	}
	for _, name := range unrecordedApps {
		if !slices.Contains(names, name) {
			t.Errorf("unrecordedApps names %s, which is not in %s", name, appsDir)
		}
		if _, err := os.Stat(filepath.Join(*fixtures, name)); err == nil {
			t.Errorf("%s has a replay fixture in %s; remove it from unrecordedApps", name, *fixtures)
		}
	}
}
