package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/bench"
)

// #786: a slow runner's results hold no calibration. The gate says so and
// judges them as any other: a missing calibration neither hides a
// regression, a mostly incomplete tier or a missing one, nor fails a good run.
func TestRunWithoutCalibration(t *testing.T) {
	incomplete := tier("S", class("sqli", 6, 5, 6, 1, 5, 0))
	incomplete.Runs, incomplete.IncompleteRuns = 12, 7
	measured := results(baseTier)
	measured.Calibration = &bench.CalibrationCost{Calls: 70, Tier: "S"}
	// It must be true with and without a baseline (#787 tester T1).
	const note = "the results hold no calibration (the nightly skips it on a slow runner, #786); the bench forces its tiers, so their rates do not depend on it\n"
	dir := t.TempDir()
	base := writeJSON(t, dir, "base.json", results(baseTier))
	unset := writeJSON(t, dir, "unset.json", results())
	tests := []struct {
		name     string
		base     string
		got      bench.Results
		code     int
		want     string
		wantNote bool
	}{
		{"good run", base, results(baseTier), 0, "ok, no compared tier worse", true},
		{"calibrated run", base, measured, 0, "ok, no compared tier worse", false},
		{"regression", base, results(tier("S", class("sqli", 6, 0, 6, 1, 5, 0))), 1, "regression: tier S: recall", true},
		{"mostly incomplete", base, results(incomplete), 1, "7 of 12 case runs incomplete", true},
		{"no tiers", base, results(), 1, "missing from the results", true},
		{"no baseline set", unset, results(baseTier), 0, "nothing to compare", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			code := run(gateArgs{tt.base, writeJSON(t, t.TempDir(), "got.json", tt.got), DefaultMaxDrop}, &out)
			if code != tt.code || !strings.Contains(out.String(), tt.want) {
				t.Fatalf("exit %d, want %d with %q: %s", code, tt.code, tt.want, out.String())
			}
			if got := strings.Contains(out.String(), note); got != tt.wantNote {
				t.Errorf("notes a missing calibration = %t, want %t: %s", got, tt.wantNote, out.String())
			}
		})
	}
}
