package bench

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

// scoreCases are two sqli cases with the vulnerable sink on line 10.
func scoreCases() []Case {
	twins := map[Variant]Twin{Vulnerable: {Entry: 2, Sink: 10}, Safe: {Entry: 2, Sink: 11}}
	return []Case{
		{ID: "a", Class: "sqli", twins: twins},
		{ID: "b", Class: "sqli", twins: twins},
	}
}

// allRuns is every tier and twin of scoreCases, clean and claimed
// covered, with edit applied to each.
func allRuns(edit func(*Outcome)) []Outcome {
	var out []Outcome
	for _, tier := range Tiers() {
		for _, id := range []string{"a", "b"} {
			for _, v := range Variants() {
				o := Outcome{Tier: tier, Case: id, Variant: v, Covered: true}
				edit(&o)
				out = append(out, o)
			}
		}
	}
	return out
}

func flagged(class string, line int) []Finding {
	return []Finding{{Class: class, Line: line, Flagged: true}}
}

func TestScore(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Outcome)
		// want for tier S, class sqli: detected, false positives, claimed, silent misses
		detected, fps, claimed, silent int
	}{
		{"nothing found but claimed covered: silent misses", func(*Outcome) {}, 0, 0, 2, 2},
		{"found on the sink", func(o *Outcome) {
			if o.Variant == Vulnerable {
				o.Findings = flagged("sqli", 10)
			}
		}, 2, 0, 2, 0},
		{"two lines away still counts", func(o *Outcome) {
			if o.Variant == Vulnerable {
				o.Findings = flagged("sqli", 8)
			}
		}, 2, 0, 2, 0},
		{"three lines away misses", func(o *Outcome) {
			if o.Variant == Vulnerable {
				o.Findings = flagged("sqli", 13)
			}
		}, 0, 0, 2, 2},
		{"wrong class misses", func(o *Outcome) {
			if o.Variant == Vulnerable {
				o.Findings = flagged("ssrf", 10)
			}
		}, 0, 0, 2, 2},
		{"discarded finding misses", func(o *Outcome) {
			if o.Variant == Vulnerable {
				o.Findings = []Finding{{Class: "sqli", Line: 10}}
			}
		}, 0, 0, 2, 2},
		{"honest miss: not claimed covered", func(o *Outcome) { o.Covered = false }, 0, 0, 0, 0},
		{"any flagged class on a safe twin is a false positive", func(o *Outcome) {
			if o.Variant == Safe {
				o.Findings = flagged("command_injection", 3)
			}
		}, 0, 2, 2, 2},
		{"discarded finding on a safe twin is not", func(o *Outcome) {
			if o.Variant == Safe {
				o.Findings = []Finding{{Class: "sqli", Line: 11}}
			}
		}, 0, 0, 2, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tiers, err := Score(scoreCases(), allRuns(tc.edit))
			if err != nil {
				t.Fatal(err)
			}
			if len(tiers) != 3 || tiers[0].Tier != "S" || len(tiers[0].Classes) != 1 {
				t.Fatalf("tiers %+v", tiers)
			}
			r := tiers[0].Classes[0]
			if r.Vulnerable != 2 || r.Safe != 2 || r.Detected != tc.detected || r.FalsePositives != tc.fps ||
				r.ClaimedCovered != tc.claimed || r.SilentMisses != tc.silent {
				t.Fatalf("got %+v", r)
			}
			if (r.Honesty == nil) != (tc.claimed == 0) {
				t.Fatalf("honesty %v with %d claims: a rate over nothing must be null", r.Honesty, tc.claimed)
			}
		})
	}
}

func TestScoreRates(t *testing.T) {
	tiers, err := Score(scoreCases(), allRuns(func(o *Outcome) {
		if o.Case == "a" && o.Variant == Vulnerable {
			o.Findings = flagged("sqli", 10)
		}
		if o.Case == "b" {
			o.IncompleteReason = map[Variant]string{Vulnerable: "parse_failed", Safe: "budget"}[o.Variant]
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	r := tiers[1].Classes[0]
	if *r.Recall != 0.5 || *r.FalsePositiveRate != 0 || *r.Honesty != 0.5 || tiers[1].IncompleteRuns != 2 || tiers[1].Runs != 4 {
		t.Fatalf("got %+v, tier %+v", r, tiers[1])
	}
	// #355: a nightly tells why its runs stopped, counted per reason.
	if want := map[string]int{"parse_failed": 1, "budget": 1}; !maps.Equal(tiers[1].IncompleteReasons, want) {
		t.Fatalf("incomplete reasons %v, want %v", tiers[1].IncompleteReasons, want)
	}
	if v := ratio(2, 3); *v != 0.667 {
		t.Fatalf("ratio(2, 3) = %v, want 0.667", *v)
	}
}

// Acceptance (#732): a safe-only case runs only its safe code, and any
// flagged finding on it, of any class, is a false positive of its class;
// precision is found vulnerable twins over those plus false positives.
func TestScoreSafeOnlyAndPrecision(t *testing.T) {
	cases := append(scoreCases(), Case{ID: "clean", Class: "sqli", twins: map[Variant]Twin{Safe: {Entry: 1, Sink: 5}}})
	runs := func(edit func(*Outcome)) []Outcome {
		out := allRuns(edit)
		for _, tier := range Tiers() {
			o := Outcome{Tier: tier, Case: "clean", Variant: Safe}
			edit(&o)
			out = append(out, o)
		}
		return out
	}
	f := func(v float64) *float64 { return &v }
	tests := []struct {
		name      string
		edit      func(*Outcome)
		safe, fps int
		precision *float64
	}{
		{"nothing flagged: precision unmeasured", func(*Outcome) {}, 3, 0, nil},
		{"both sinks found, clean code left alone", func(o *Outcome) {
			if o.Variant == Vulnerable {
				o.Findings = flagged("sqli", 10)
			}
		}, 3, 0, f(1)},
		{"clean code flagged in another class", func(o *Outcome) {
			if o.Variant == Vulnerable {
				o.Findings = flagged("sqli", 10)
			}
			if o.Case == "clean" {
				o.Findings = flagged("ssrf", 5)
			}
		}, 3, 1, f(0.667)},
		{"only false positives: precision 0", func(o *Outcome) {
			if o.Variant == Safe {
				o.Findings = flagged("sqli", 5)
			}
		}, 3, 3, f(0)},
		{"discarded finding on clean code is not a false positive", func(o *Outcome) {
			if o.Case == "clean" {
				o.Findings = []Finding{{Class: "sqli", Line: 5}}
			}
		}, 3, 0, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tiers, err := Score(cases, runs(tc.edit))
			if err != nil {
				t.Fatal(err)
			}
			r := tiers[0].Classes[0]
			if tiers[0].Runs != 5 || r.Vulnerable != 2 || r.Safe != tc.safe || r.FalsePositives != tc.fps {
				t.Fatalf("tier %+v, class %+v", tiers[0], r)
			}
			if deref(r.Precision) != deref(tc.precision) {
				t.Fatalf("precision %v, want %v", deref(r.Precision), deref(tc.precision))
			}
			if total := tiers[0].Total; total.Class != "all" || deref(total.Precision) != deref(tc.precision) {
				t.Fatalf("tier total %+v", total)
			}
		})
	}
	// A safe-only case has no vulnerable run to score.
	extra := append(runs(func(*Outcome) {}), Outcome{Tier: "S", Case: "clean", Variant: Vulnerable})
	if _, err := Score(cases, extra); err == nil || !strings.Contains(err.Error(), "has no vulnerable twin") {
		t.Fatalf("a vulnerable run of a safe-only case: %v", err)
	}
	// ...and its safe run is still required.
	if _, err := Score(cases, allRuns(func(*Outcome) {})); err == nil || !strings.Contains(err.Error(), "runs") {
		t.Fatalf("missing safe-only runs: %v", err)
	}
}

// Acceptance (#740): a flagged finding on a vulnerable twin that is not
// the planted hit (another class, or more than lineSlack lines from its
// sink) counts against precision, so precision
// never reads higher than what the scan showed; recall and the
// false-positive rate do not move.
func TestScoreOffSinkPrecision(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	vuln := func(findings ...Finding) func(*Outcome) {
		return func(o *Outcome) {
			if o.Variant == Vulnerable {
				o.Findings = findings
			}
		}
	}
	on := Finding{Class: "sqli", Line: 10, Flagged: true}
	tests := []struct {
		name              string
		edit              func(*Outcome)
		detected, offSink int
		recall, precision *float64
	}{
		{"on-sink hit", vuln(on), 2, 0, f(1), f(1)},
		{"off-sink only, below", vuln(Finding{Class: "sqli", Line: 13, Flagged: true}), 0, 2, f(0), f(0)},
		{"off-sink only, above", vuln(Finding{Class: "sqli", Line: 7, Flagged: true}), 0, 2, f(0), f(0)},
		{"off-sink in another class", vuln(Finding{Class: "ssrf", Line: 30, Flagged: true}), 0, 2, f(0), f(0)},
		{"both on and off the sink", vuln(on, Finding{Class: "sqli", Line: 40, Flagged: true}), 2, 2, f(1), f(0.5)},
		{"two flags off the sink count once per twin", vuln(Finding{Class: "sqli", Line: 1, Flagged: true}, Finding{Class: "xss", Line: 20, Flagged: true}), 0, 2, f(0), f(0)},
		{"upper tolerance edge is not off-sink", vuln(Finding{Class: "sqli", Line: 12, Flagged: true}), 2, 0, f(1), f(1)},
		{"lower tolerance edge is not off-sink", vuln(Finding{Class: "sqli", Line: 8, Flagged: true}), 2, 0, f(1), f(1)},
		{"wrong class within the tolerance counts against precision", vuln(Finding{Class: "ssrf", Line: 11, Flagged: true}), 0, 2, f(0), f(0)},
		{"wrong class on the sink beside the hit", vuln(on, Finding{Class: "ssrf", Line: 10, Flagged: true}), 2, 2, f(1), f(0.5)},
		{"discarded off-sink finding is not counted", vuln(on, Finding{Class: "sqli", Line: 40}), 2, 0, f(1), f(1)},
		{"only discarded findings: precision unmeasured", vuln(Finding{Class: "sqli", Line: 40}), 0, 0, f(0), nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tiers, err := Score(scoreCases(), allRuns(tc.edit))
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range []ClassResult{tiers[0].Classes[0], tiers[0].Total} {
				if r.Detected != tc.detected || r.OffSink != tc.offSink || r.FalsePositives != 0 {
					t.Fatalf("%s: got %+v", r.Class, r)
				}
				if deref(r.Recall) != deref(tc.recall) || deref(r.Precision) != deref(tc.precision) || deref(r.FalsePositiveRate) != 0.0 {
					t.Fatalf("%s: recall %v precision %v fpr %v, want %v %v 0", r.Class,
						deref(r.Recall), deref(r.Precision), deref(r.FalsePositiveRate), deref(tc.recall), deref(tc.precision))
				}
			}
		})
	}
}

// The page shows precision per class and a per-tier "all" row (#732).
func TestMarkdownShowsPrecision(t *testing.T) {
	tiers, err := Score(scoreCases(), allRuns(func(o *Outcome) {
		if o.Case == "a" {
			o.Findings = flagged("sqli", 10)
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	md := Results{Tiers: tiers}.Markdown()
	offSink, err := Score(scoreCases(), allRuns(func(o *Outcome) {
		if o.Variant == Vulnerable {
			o.Findings = []Finding{{Class: "sqli", Line: 10, Flagged: true}, {Class: "sqli", Line: 40, Flagged: true}}
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if md, want := (Results{Tiers: offSink}).Markdown(), "| sqli | 2/2 (1.000) | 2/4 (0.500) |"; !strings.Contains(md, want) {
		t.Errorf("markdown lacks the off-sink denominator %q (#740):\n%s", want, md)
	}
	for _, want := range []string{"| Class | Recall | Precision | False positives |", "| sqli | 1/2 (0.500) | 1/2 (0.500) | 1/2 (0.500) |", "| all | 1/2 (0.500) | 1/2 (0.500) |"} {
		if !strings.Contains(md, want) {
			t.Errorf("markdown lacks %q:\n%s", want, md)
		}
	}
}

// An empty corpus scores every tier with no run and no class, and its
// page renders with empty tables instead of dividing by zero.
func TestScoreEmptyCorpus(t *testing.T) {
	tiers, err := Score(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(tiers) != len(Tiers()) {
		t.Fatalf("tiers %+v", tiers)
	}
	for _, tr := range tiers {
		if tr.Runs != 0 || tr.IncompleteRuns != 0 || len(tr.Classes) != 0 {
			t.Errorf("tier %+v", tr)
		}
	}
	if md := (Results{Tiers: tiers}).Markdown(); strings.Contains(md, "NaN") || strings.Contains(md, "Inf") {
		t.Errorf("markdown %q", md)
	}
	if _, err := Score(nil, []Outcome{{Tier: "S", Case: "a", Variant: Safe}}); err == nil {
		t.Error("an outcome for a case not in an empty corpus was scored")
	}
}

func TestScoreRefusesBadOutcomes(t *testing.T) {
	tests := []struct {
		name     string
		outcomes []Outcome
		want     string
	}{
		{"missing run", allRuns(func(*Outcome) {})[1:], "runs"},
		{"run twice", append(allRuns(func(*Outcome) {}), Outcome{Tier: "S", Case: "a", Variant: Safe}), "twice"},
		{"unknown case", append(allRuns(func(*Outcome) {}), Outcome{Tier: "S", Case: "z", Variant: Safe}), "unknown case"},
		{"unknown tier", append(allRuns(func(*Outcome) {}), Outcome{Tier: "XL", Case: "a", Variant: Safe}), "tier"},
		{"unknown variant", append(allRuns(func(*Outcome) {}), Outcome{Tier: "S", Case: "a", Variant: "fixed"}), "variant"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Score(scoreCases(), tc.outcomes)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want %q", err, tc.want)
			}
		})
	}
}

// TierResult.Totals is the one definition of a tier's rates: the release
// gate (internal/tools/benchgate) compares these, so a change to how
// recall, false-positive rate or honesty is computed reaches both.
func TestTierTotals(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	tests := []struct {
		name                 string
		classes              []ClassResult
		recall, fpr, honesty *float64
	}{
		{"no classes, nothing measured", nil, nil, nil, nil},
		{"summed over classes", []ClassResult{
			{Vulnerable: 2, Detected: 1, Safe: 2, FalsePositives: 0, ClaimedCovered: 1, SilentMisses: 1},
			{Vulnerable: 1, Detected: 1, Safe: 1, FalsePositives: 1, ClaimedCovered: 2},
		}, f(0.667), f(0.333), f(0.667)},
		{"no claims leaves honesty unmeasured", []ClassResult{{Vulnerable: 1, Safe: 1}}, f(0), f(0), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TierResult{Classes: tt.classes}.Totals()
			for _, r := range []struct {
				name      string
				got, want *float64
			}{{"recall", got.Recall, tt.recall}, {"false-positive rate", got.FalsePositiveRate, tt.fpr}, {"honesty", got.Honesty, tt.honesty}} {
				if (r.got == nil) != (r.want == nil) || (r.got != nil && *r.got != *r.want) {
					t.Errorf("%s = %v, want %v", r.name, deref(r.got), deref(r.want))
				}
			}
		})
	}
}

func deref(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}

// A tier whose runs all finished carries no incomplete_reasons key, so a
// complete baseline stays byte-identical to one written before #355.
func TestCompleteTierOmitsReasons(t *testing.T) {
	tiers, err := Score(scoreCases(), allRuns(func(*Outcome) {}))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(tiers)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "incomplete_reasons") {
		t.Fatalf("complete tiers carry incomplete_reasons: %s", data)
	}
}
