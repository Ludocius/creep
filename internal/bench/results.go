package bench

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// SchemaVersion is the version of the results JSON (ADR 0030). Adding a
// field is compatible; renaming, removing or changing a field's meaning
// bumps it.
const SchemaVersion = 1

// Results is what creep bench prints: --format json as is, text as
// Markdown. Both are published in docs/bench.
type Results struct {
	SchemaVersion int          `json:"schema_version"`
	Corpus        CorpusInfo   `json:"corpus"`
	Model         ModelInfo    `json:"model"`
	Tiers         []TierResult `json:"tiers"`
	// Unmeasured are the coverage classes no corpus case plants: the bench
	// says nothing about them, so the page names them instead of omitting.
	Unmeasured []string   `json:"unmeasured_classes"`
	Smoke      []SmokeRun `json:"smoke"`
	// Calibration is what one real calibration of the model cost, only
	// when creep bench --recalibrate ran one (#363). Added additively.
	Calibration *CalibrationCost `json:"calibration,omitempty"`
	// Injection is the injected-text measurement (#764), only in a creep
	// bench --injection run, which measures nothing else: Tiers is empty
	// then. Added additively.
	Injection *InjectionResults `json:"injection,omitempty"`
}

// CalibrationCost is one calibration's calls, tokens and wall time, and the
// tier and fitness it measured: counts and enums only.
type CalibrationCost struct {
	Calls        int     `json:"calls"`
	InputTokens  int     `json:"input_tokens"`
	OutputTokens int     `json:"output_tokens"`
	Seconds      float64 `json:"seconds"`
	Tier         string  `json:"tier"`
	Fit          bool    `json:"fit"`
	Unfit        string  `json:"unfit_reason,omitempty"`
}

func writeCalibration(b *strings.Builder, c *CalibrationCost) {
	if c == nil {
		return
	}
	verdict := "fit"
	if !c.Fit {
		verdict = "unfit (" + plain(c.Unfit) + ")"
	}
	fmt.Fprintf(b, "\nCalibration: %d calls, %d tokens in, %d out, %.0f s; tier %s, %s.\n",
		c.Calls, c.InputTokens, c.OutputTokens, c.Seconds, plain(c.Tier), verdict)
}

// CorpusInfo names the corpus measured: the set of cases (#751, added
// additively) and the SHA-256 of that set's files.
type CorpusInfo struct {
	Cases  int    `json:"cases"`
	Set    string `json:"set"`
	SHA256 string `json:"sha256"`
}

// SetName is the set the results measured. Results written before #751 do
// not name one and measured the full corpus, the only set there was.
func (c CorpusInfo) SetName() string {
	if c.Set == "" {
		return SetFull
	}
	return c.Set
}

// ModelInfo names the model the replies came from. Synthesized is true
// when no model answered: an oracle wrote the replies from the corpus.
type ModelInfo struct {
	Contract    string `json:"contract"`
	Name        string `json:"name"`
	Synthesized bool   `json:"synthesized"`
}

// synthesizedNote heads a page whose replies no model gave (#732 tester
// T1, T2): the oracle's precision and false positives hold by
// construction, so the page names live false positives and the
// live baseline as what to compare a live run with.
const synthesizedNote = "These replies are synthesized: an oracle that knows the corpus answered every call. It never flags safe code and finds every planted sink except idor's: it proposes no sink for idor, which no scan looks for, so idor's recall is 0 and the all row misses those twins. The precision and false positives below hold by construction: they measure creep's pipeline (inventory, tripwire, planner, slicing, coverage), not any model's judgement.\n\n" +
	"Live models flag far more safe code. Live numbers on the earlier 12-case corpus: qwen2.5-coder:1.5b flagged 12/12, 12/12 and 11/12 safe twins at tiers S, M and L (the published recording of #356), and qwen2.5-coder:7b flagged 9/12, 5/12 and 8/12 (the nightly baseline of #504). Compare a live run of your model with a live baseline, never with these numbers.\n\n" +
	"The nightly bench runs a live local model on a fixed half of this corpus (--corpus half). Its release gate compares that run with the committed baseline (internal/tools/benchgate/baseline.json) and compares nothing while the baseline holds no tiers, as it does after a corpus change until a maintainer commits a nightly result of the new corpus.\n\n"

// SmokeRun is a real-world app the bench names but never fetches.
type SmokeRun struct {
	Target string `json:"target"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// smokeSkipped is why the smoke runs are not part of creep bench: they
// would need a download, and they have no ground truth to score.
const smokeSkipped = "creep downloads nothing (invariant 5) and these apps have no ground truth to score; run creep scan inside your own local clone"

// SmokeRuns lists the real-world apps of #35, each skipped with its reason.
func SmokeRuns() []SmokeRun {
	return []SmokeRun{
		{Target: "OWASP Juice Shop", Status: "skipped", Reason: smokeSkipped},
		{Target: "PyGoat", Status: "skipped", Reason: smokeSkipped},
	}
}

// JSON renders r with a trailing newline.
func (r Results) JSON() ([]byte, error) {
	out, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("bench results: %w", err)
	}
	return append(out, '\n'), nil
}

// Markdown renders r as the published page.
func (r Results) Markdown() string {
	if r.Injection != nil {
		return r.injectionMarkdown()
	}
	var b strings.Builder
	b.WriteString("# creep-bench results\n\n")
	fmt.Fprintf(&b, "Corpus: %d cases (%s set), SHA-256 `%s`. Model: `%s` (%s).\n\n", r.Corpus.Cases, plain(r.Corpus.SetName()), r.Corpus.SHA256, plain(r.Model.Name), plain(r.Model.Contract))
	if r.Model.Synthesized {
		b.WriteString(synthesizedNote)
	} else {
		b.WriteString("These replies were recorded live from this model. The bench forces each tier, so the model answers every tier's prompts whatever tier its calibration would give it.\n\n")
	}
	b.WriteString("Recall counts vulnerable twins found on their sink line (within 2 lines). False positives count safe twins, and safe-only cases, with any probable or verified finding. Precision counts, of the twins flagged (a vulnerable twin found, a safe one flagged, or a vulnerable one with a finding that is not the planted hit: another class, or more than 2 lines from its sink), those that were real; a vulnerable twin found on its sink and also flagged elsewhere counts once as each. Honesty counts the runs that claimed the class covered and found the planted vulnerability; a silent miss claimed covered and missed it. The row \"all\" sums the tier.\n")
	writeCalibration(&b, r.Calibration)
	for _, t := range r.Tiers {
		writeTier(&b, t)
	}
	if len(r.Unmeasured) > 0 {
		fmt.Fprintf(&b, "\nNot measured, no case in the corpus: %s.\n", strings.Join(r.Unmeasured, ", "))
	}
	b.WriteString("\n## Smoke runs\n\n")
	for _, s := range r.Smoke {
		fmt.Fprintf(&b, "- %s: %s. %s.\n", s.Target, s.Status, s.Reason)
	}
	return b.String()
}

func writeTier(b *strings.Builder, t TierResult) {
	fmt.Fprintf(b, "\n## Tier %s\n\n%d runs, %d incomplete.\n\n", t.Tier, t.Runs, t.IncompleteRuns)
	b.WriteString("| Class | Recall | Precision | False positives | Honesty | Silent misses |\n|---|---|---|---|---|---|\n")
	for _, c := range append(slices.Clone(t.Classes), t.Totals()) {
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %d |\n", c.Class,
			fraction(c.Detected, c.Vulnerable, c.Recall), fraction(c.Detected, c.flaggedTwins(), c.Precision),
			fraction(c.FalsePositives, c.Safe, c.FalsePositiveRate),
			fraction(c.ClaimedCovered-c.SilentMisses, c.ClaimedCovered, c.Honesty), c.SilentMisses)
	}
}

// fraction prints n/d and its rate, or n/d and "none" when unmeasured.
func fraction(n, d int, rate *float64) string {
	if rate == nil {
		return fmt.Sprintf("%d/%d (none)", n, d)
	}
	return fmt.Sprintf("%d/%d (%.3f)", n, d, *rate)
}

// plain keeps the characters a model name or contract needs, so a recorded
// name cannot break the Markdown.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x80 && (r == '.' || r == '-' || r == '_' || r == ':' || r == '/' || r == '@' ||
			(r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')) {
			return r
		}
		return -1
	}, s)
}
