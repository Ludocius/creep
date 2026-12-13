package report

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// RunModel names the model a run used and how it was calibrated, so a
// report can be compared with another run or audited later (#484). It
// holds the calibrated tier, the contract, a preset or model name and the
// calibration source: never a secret, an environment value, an endpoint
// URL or a command line. Every field is optional ("" for unknown) and part
// of RunInfo in report v1 (additive, ADR 0009 #26 amendment).
type RunModel struct {
	Tier        string `json:"tier,omitempty"`        // S, M or L
	Contract    string `json:"contract,omitempty"`    // openai, anthropic or command
	Model       string `json:"model,omitempty"`       // preset name, or the HTTP model name
	Calibration string `json:"calibration,omitempty"` // cached or measured
}

// The closed sets a RunModel field may take.
var (
	runTiers        = []string{"S", "M", "L"}
	runContracts    = []string{"openai", "anthropic", "command"}
	runCalibrations = []string{CalibrationCached, CalibrationMeasured}
)

// Calibration sources: the tier came from the user's calibration cache, or
// from a calibration this run measured.
const (
	CalibrationCached   = "cached"
	CalibrationMeasured = "measured"
)

// modelNamePattern bounds a model or preset name: the characters model
// names use (qwen2.5-coder:1.5b, models/gemini-pro), no space, quote,
// markup or '@', so a name can never carry a command line, a URL's
// credentials or break a format.
var modelNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/+-]{0,127}$`)

// ValidModelName reports whether s may be recorded as RunModel.Model. The
// CLI drops a name that fails it rather than failing the scan.
func ValidModelName(s string) bool { return modelNamePattern.MatchString(s) }

// check refuses a field outside its closed set or pattern, so New and
// ReadJSON never pass on a planted value.
func (m RunModel) check() error {
	switch {
	case m.Tier != "" && !slices.Contains(runTiers, m.Tier):
		return fmt.Errorf("%w: run tier %q", ErrInvalid, m.Tier)
	case m.Contract != "" && !slices.Contains(runContracts, m.Contract):
		return fmt.Errorf("%w: run contract %q", ErrInvalid, m.Contract)
	case m.Model != "" && !ValidModelName(m.Model):
		return fmt.Errorf("%w: run model name %q", ErrInvalid, m.Model)
	case m.Calibration != "" && !slices.Contains(runCalibrations, m.Calibration):
		return fmt.Errorf("%w: run calibration %q", ErrInvalid, m.Calibration)
	}
	return nil
}

// Text is the one-line model summary of the HTML and text reports, ""
// when nothing is known.
func (m RunModel) Text() string { return m.line(func(s string) string { return s }) }

// line joins the known fields; quote formats each value for its format.
func (m RunModel) line(quote func(string) string) string {
	var parts []string
	if m.Model != "" {
		parts = append(parts, quote(m.Model))
	}
	if m.Contract != "" {
		parts = append(parts, "contract "+quote(m.Contract))
	}
	if m.Tier != "" {
		parts = append(parts, "tier "+quote(m.Tier))
	}
	switch m.Calibration {
	case CalibrationCached:
		parts = append(parts, "calibration from cache")
	case CalibrationMeasured:
		parts = append(parts, "calibration measured in this run")
	}
	if len(parts) == 0 {
		return ""
	}
	return "Model: " + strings.Join(parts, ", ") + "."
}
