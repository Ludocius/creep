package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/report"
)

// Acceptance (#484): a real scan writes the calibrated tier, the contract,
// the model name and the calibration source into report.json, and the same
// into report.md and report.sarif.
func TestScanReportRecordsRunModel(t *testing.T) {
	tests := []struct {
		name   string
		tier   calibrate.Tier
		cached bool
		want   report.RunModel
		md     string
	}{
		{"measured", calibrate.TierM, false,
			report.RunModel{Tier: "M", Contract: "openai", Model: "test-model", Calibration: report.CalibrationMeasured},
			"Model: `test-model`, contract `openai`, tier `M`, calibration measured in this run."},
		{"from cache", calibrate.TierL, true,
			report.RunModel{Tier: "L", Contract: "openai", Model: "test-model", Calibration: report.CalibrationCached},
			"Model: `test-model`, contract `openai`, tier `L`, calibration from cache."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"src/copy.c": cSource}, "")
			deps := fakeDeps(&fakeModel{}, tt.tier)
			calibrateFn := deps.calibrate
			deps.calibrate = func(ctx context.Context, opts calibrate.CacheOptions) (calibrate.Calibration, error) {
				cal, err := calibrateFn(ctx, opts)
				cal.Cached = tt.cached
				return cal, err
			}
			code, out, errOut := runScanWith(deps, "scan", "--config", cfg)
			if code != exitcode.OK {
				t.Fatalf("exit %d, want %d\n%s\n%s", code, exitcode.OK, out, errOut)
			}
			rep, err := readLastReport()
			if err != nil {
				t.Fatal(err)
			}
			if rep.Run.RunModel != tt.want {
				t.Errorf("report.json run = %+v, want %+v", rep.Run.RunModel, tt.want)
			}
			md := readStateFile(t, "report.md")
			if !strings.Contains(md, tt.md) {
				t.Errorf("report.md lacks %q", tt.md)
			}
			sarif := readStateFile(t, "report.sarif")
			for _, w := range []string{`"tier": "` + tt.want.Tier + `"`, `"model": "test-model"`, `"calibration": "` + tt.want.Calibration + `"`} {
				if !strings.Contains(sarif, w) {
					t.Errorf("report.sarif lacks %s", w)
				}
			}
			// A run that reads at its own tier's step writes no read tier (#570).
			checkReportReadTier(t, "")
		})
	}
}
