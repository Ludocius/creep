package reader

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// unrecordedApps are testdata apps with no reader case or fixture yet
// (#773): tier S fixtures come from a real model run, and the corpus's new
// languages wait for one instead of a synthesized stand-in. Until then the
// discover package scores them with the tripwire alone (TestTripwireRecall).
// An app leaves this set in the PR that records it, with its appCases entry
// (#782).
var unrecordedApps = []string{
	"go-notes", "php-notes", "java-notes", "ruby-notes", "csharp-notes", "ts-notes",
	"kotlin-notes", "rust-notes", "scala-notes", "elixir-notes",
}

// TestUnrecordedAppsHaveNoFixture keeps unrecordedApps honest: each name is
// a real app with no case and no fixture at any tier, so a recorded app
// cannot stay out of TestAppsReplay and a removed one cannot linger here.
func TestUnrecordedAppsHaveNoFixture(t *testing.T) {
	for _, name := range unrecordedApps {
		if _, err := os.Stat(filepath.Join(appsDir, name, "expected.json")); err != nil {
			t.Errorf("unrecordedApps names %s: %v", name, err)
		}
		if slices.ContainsFunc(appCases, func(c appCase) bool { return c.app == name }) {
			t.Errorf("%s has an appCases entry; remove it from unrecordedApps", name)
		}
		for _, tier := range replayTiers {
			dir := appSet.fixtureDir(tier, name)
			if _, err := os.Stat(dir); err == nil {
				t.Errorf("%s has a replay fixture in %s; remove it from unrecordedApps", name, dir)
			}
		}
	}
}
