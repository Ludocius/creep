package cli

import (
	"time"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/redact"
)

// calibrationOptions is the calibration cache lookup of every command for
// model under cfg. It always carries the model.env values (#401 A1), so no
// command looks up another cache key than the scan (v0.7 review A10);
// callers set CacheOnly or Recalibrate.
func calibrationOptions(cfg config.Config, model *models.HTTP, red *redact.Redactor, getenv func(string) string) calibrate.CacheOptions {
	return calibrate.CacheOptions{
		Options:  calibrate.Options{Seed: calibrationSeed, Model: model, Redactor: red},
		MaxAge:   time.Duration(cfg.Calibration.CacheDays) * 24 * time.Hour,
		ModelEnv: modelEnvPairs(cfg.Model, getenv),
	}
}
