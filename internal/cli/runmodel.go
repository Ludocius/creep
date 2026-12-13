package cli

import (
	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/report"
)

// runModel is what the report's run section records about the model
// (#484): the calibrated tier, the contract, the preset name or the HTTP
// model name, and whether the tier came from the cache. It never reads
// model.run, model.env or the endpoint URL, so no command line, environment
// value or credential reaches a report; a custom command records no name,
// and a name outside report.ValidModelName is dropped, not reported.
// readTier is the lower tier the reader ran at (#570), "" for none.
func runModel(m config.Model, cal calibrate.Calibration, readTier string) report.RunModel {
	rm := report.RunModel{Tier: string(cal.Tier), Contract: m.Contract, Calibration: report.CalibrationMeasured, ReadTier: readTier}
	if cal.Cached {
		rm.Calibration = report.CalibrationCached
	}
	name := m.Name
	if m.Contract == "command" {
		name = m.Preset
	}
	if report.ValidModelName(name) {
		rm.Model = name
	}
	return rm
}
