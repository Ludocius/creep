package cli

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
)

// The scan hands the calibration cache each model.env name with its value
// (#385 review A1), so a value that picks another model (ANTHROPIC_MODEL)
// is another cache key; calibrate keeps only a keyed digest of them.
func TestScanKeysCalibrationOnModelEnvValues(t *testing.T) {
	for _, value := range []string{"claude-haiku-5-5", "claude-sonnet-5-5"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("CREEP_TEST_PICK_MODEL", value)
			var got []string
			deps := scanDeps{
				connect: func(*config.Resolved, string, io.Writer) (modelLink, error) {
					return modelLink{send: (&fakeModel{}).send, close: func() error { return nil }}, nil
				},
				calibrate: func(_ context.Context, opts calibrate.CacheOptions) (calibrate.Calibration, error) {
					got = opts.ModelEnv
					return calibrate.Calibration{}, errors.New("stop after the lookup")
				},
			}
			cfg := scanRepo(t, map[string]string{"main.go": "package main\n"}, "  env: [CREEP_TEST_PICK_MODEL]\n")
			runScanWith(deps, "scan", "--config", cfg)
			if want := []string{"CREEP_TEST_PICK_MODEL", value}; !slices.Equal(got, want) {
				t.Fatalf("calibration ModelEnv %q, want %q", got, want)
			}
		})
	}
}

func TestModelEnvPairs(t *testing.T) {
	env := map[string]string{"A": "1", "B": ""}
	for _, tt := range []struct {
		names []string
		want  []string
	}{
		{nil, nil},
		{[]string{"A"}, []string{"A", "1"}},
		{[]string{"B", "A"}, []string{"B", "", "A", "1"}},
	} {
		got := modelEnvPairs(config.Model{Env: tt.names}, func(k string) string { return env[k] })
		if !slices.Equal(got, tt.want) {
			t.Errorf("%v: %q, want %q", tt.names, got, tt.want)
		}
	}
}

// Every command's calibration lookup is built by calibrationOptions (v0.7
// review A10), so none can drop the model.env values and look up another
// cache key than the scan; it sets neither CacheOnly nor Recalibrate, which
// each caller chooses.
func TestCalibrationOptionsCarryModelEnv(t *testing.T) {
	cfg := config.Config{Model: config.Model{Env: []string{"PICK"}}}
	cfg.Calibration.CacheDays = 30
	got := calibrationOptions(cfg, nil, nil, func(k string) string { return map[string]string{"PICK": "m"}[k] })
	if want := []string{"PICK", "m"}; !slices.Equal(got.ModelEnv, want) {
		t.Errorf("ModelEnv %q, want %q", got.ModelEnv, want)
	}
	if got.Seed != calibrationSeed || got.MaxAge != 30*24*time.Hour || got.CacheOnly || got.Recalibrate {
		t.Errorf("options %+v, want the calibration seed, 30 days, neither CacheOnly nor Recalibrate", got)
	}
}
