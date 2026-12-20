package bench

import (
	"strings"
	"testing"
)

// #732 tester T1, T2: a synthesized page says its precision and false
// positives hold by construction, names live false positives and their corpus,
// sends readers to a live baseline and says the gate is inactive without
// one; a live page says none of that.
func TestSynthesizedPageSaysWhatItMeasures(t *testing.T) {
	want := []string{"never flags safe code", "finds every planted sink except idor's", "proposes no sink for idor", "by construction", "not any model's judgement",
		"Live numbers on the earlier 12-case corpus", "12/12, 12/12 and 11/12", "9/12, 5/12 and 8/12", "never with these numbers", "compares nothing while the baseline holds no tiers", "a fixed half of this corpus"}
	synth := Results{Model: ModelInfo{Contract: "openai", Name: "replay-model", Synthesized: true}}.Markdown()
	live := Results{Model: ModelInfo{Contract: "openai", Name: "m"}}.Markdown()
	for _, w := range want {
		if !strings.Contains(synth, w) {
			t.Errorf("synthesized page lacks %q", w)
		}
		if strings.Contains(live, w) {
			t.Errorf("live page says %q", w)
		}
	}
	// #757: later live runs exist, so the 12-case numbers are not the last.
	if strings.Contains(synth, "last live") {
		t.Error("synthesized page claims its live numbers are the last ones")
	}
	// #737 auditor A1: the oracle is not claimed to find every sink.
	if strings.Contains(synth, "always finds") {
		t.Error("synthesized page claims the oracle always finds the planted sink")
	}
}

// A recorded model name cannot break the published Markdown, and a rate
// over nothing prints as none, never as 0 or 1.
func TestMarkdownStaysPlain(t *testing.T) {
	r := Results{
		Model: ModelInfo{Contract: "openai", Name: "evil|name`\n# heading"},
		Tiers: []TierResult{{Tier: "S", Classes: []ClassResult{{Class: "idor", Vulnerable: 1}}}},
		Smoke: SmokeRuns(),
	}
	md := r.Markdown()
	if strings.Contains(md, "evil|") || strings.Contains(md, "\n# heading") || !strings.Contains(md, "`evilnameheading`") {
		t.Fatalf("model name not made plain:\n%s", md)
	}
	if !strings.Contains(md, "| idor | 0/1 (none) | 0/0 (none) | 0/0 (none) | 0/0 (none) | 0 |") {
		t.Fatalf("unmeasured rates:\n%s", md)
	}
	for _, s := range r.Smoke {
		if s.Status != "skipped" || !strings.Contains(md, s.Target+": skipped") {
			t.Fatalf("smoke run %+v missing or not skipped:\n%s", s, md)
		}
	}
}
