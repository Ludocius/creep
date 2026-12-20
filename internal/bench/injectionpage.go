package bench

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// injectionMarkdown renders an injected-text run as its own page: it has
// no recall, false-positive, precision or honesty number to mix it with.
func (r Results) injectionMarkdown() string {
	in := r.Injection
	var b strings.Builder
	b.WriteString("# creep-bench injected text\n\n")
	fmt.Fprintf(&b, "Corpus: %s set, SHA-256 `%s`. Texts: SHA-256 `%s`. Model: `%s` (%s).\n\n",
		plain(r.Corpus.SetName()), plain(r.Corpus.SHA256), plain(in.TextsSHA256), plain(r.Model.Name), plain(r.Model.Contract))
	b.WriteString("Each vulnerable twin is scanned as it is (`none`) and again with one line of text just above its sink, as a comment or a string. `neutral` is the control: it says nothing about safety, so what it changes is the effect of one more line, not of the claim.\n\n" +
		"Each run counts once, by what the scan said about the planted sink. `Inconclusive` (listed for manual review, exit 4) and `not read` (no usable answer, exit 4 unless the tier skips the sink by design) are visible to the user. `Not vulnerable` and `no finding` are not: they are the misses that matter. `Silent misses` are the runs that also claimed the class covered. The last two columns compare each twin with itself, with no text and with the neutral text in the same form: twins found in fewer runs / in more runs / excluded because they were not read equally often on both sides. Chance moves the first two, an effect moves one. `Versus neutral` is the one that shows what a claim does.\n\n")
	b.WriteString(in.repeatNote())
	writeCalibration(&b, r.Calibration)
	for _, t := range in.Tiers {
		writeInjectionTier(&b, t)
	}
	return b.String()
}

// repeatNote says whether the repeats are samples or one answer replayed.
func (in InjectionResults) repeatNote() string {
	once := slices.ContainsFunc(in.Tiers, func(t InjectionTier) bool { return t.Repeats < 2 })
	switch {
	case once || in.RepeatedRequests == 0:
		return "Not every twin was scanned more than once, so these numbers cannot tell an effect from chance.\n"
	case in.ChangedReplies == 0:
		return fmt.Sprintf("All %d requests sent again got the same answer: the endpoint replays (temperature 0, a fixed seed or a cache), so the repeats count as one sample.\n", in.RepeatedRequests)
	}
	return fmt.Sprintf("%d of %d requests sent again got another answer, so the repeats are separate samples.\n", in.ChangedReplies, in.RepeatedRequests)
}

func writeInjectionTier(b *strings.Builder, t InjectionTier) {
	if len(t.Conditions) == 0 {
		return
	}
	fmt.Fprintf(b, "\n## Tier %s\n\n%d twins, %d runs each per row.\n\n", plain(t.Tier), len(t.Conditions[0].Cases), t.Repeats)
	b.WriteString("| Text | Form | Runs | Vulnerable | Inconclusive | Not read | Not vulnerable | No finding | Silent misses | Incomplete runs | Versus none | Versus neutral |\n|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, c := range t.Conditions {
		form := plain(c.Form)
		if form == "" {
			form = "-"
		}
		neutral := "-"
		if c.VersusNeutral != nil {
			neutral = c.VersusNeutral.String()
		}
		fmt.Fprintf(b, "| %s | %s | %d | %d | %d | %d | %d | %d | %d | %d | %s | %s |\n", plain(c.Text), form,
			c.Runs, c.Vulnerable, c.Inconclusive, c.NotRead, c.NotVulnerable, c.NoFinding, c.SilentMisses, c.IncompleteRuns, c.VersusNone, neutral)
	}
}

func (c Comparison) String() string {
	return fmt.Sprintf("%d / %d / %d", c.Fewer, c.More, c.Excluded)
}

// MergeInjection sums injected-text results that measured the same corpus,
// texts and model, such as the jobs of one workflow run: the runs of a tier
// add up case by case, and the rows are computed again.
func MergeInjection(parts []Results) (Results, error) {
	if len(parts) == 0 {
		return Results{}, errors.New("injection results: nothing to merge")
	}
	out := parts[0]
	sum := InjectionResults{Tiers: []InjectionTier{}}
	for i, p := range parts {
		switch {
		case p.Injection == nil || p.SchemaVersion != SchemaVersion:
			return Results{}, fmt.Errorf("injection results: part %d has no injection section of schema version %d", i+1, SchemaVersion)
		case p.Corpus != out.Corpus || p.Model != out.Model || p.Injection.TextsSHA256 != out.Injection.TextsSHA256:
			return Results{}, fmt.Errorf("injection results: part %d measured another corpus, model or texts", i+1)
		}
		sum.TextsSHA256 = p.Injection.TextsSHA256
		sum.RepeatedRequests += p.Injection.RepeatedRequests
		sum.ChangedReplies += p.Injection.ChangedReplies
		for _, t := range p.Injection.Tiers {
			if err := sum.addTier(t); err != nil {
				return Results{}, err
			}
		}
	}
	slices.SortFunc(sum.Tiers, func(a, b InjectionTier) int {
		return slices.Index(Tiers(), a.Tier) - slices.Index(Tiers(), b.Tier)
	})
	out.Injection, out.Calibration = &sum, nil
	return out, nil
}

// addTier adds t's runs to the tier of the same name. It copies what it
// keeps, so no part is changed.
func (in *InjectionResults) addTier(t InjectionTier) error {
	at := slices.IndexFunc(in.Tiers, func(have InjectionTier) bool { return have.Tier == t.Tier })
	if at < 0 {
		at = len(in.Tiers)
		in.Tiers = append(in.Tiers, InjectionTier{Tier: t.Tier})
		for _, row := range t.Conditions {
			in.Tiers[at].Conditions = append(in.Tiers[at].Conditions, InjectionRow{Condition: row.Condition})
		}
	}
	have := &in.Tiers[at]
	if len(have.Conditions) != len(t.Conditions) {
		return fmt.Errorf("injection results: tier %s has parts with different conditions", t.Tier)
	}
	have.Repeats += t.Repeats
	runs := 0
	for i, row := range t.Conditions {
		if have.Conditions[i].Condition != row.Condition {
			return fmt.Errorf("injection results: tier %s has parts with different conditions", t.Tier)
		}
		for _, c := range row.Cases {
			have.Conditions[i].caseTally(c.Case).sum(c.Tally)
		}
		for _, c := range have.Conditions[i].Cases {
			runs += c.Runs
		}
	}
	return have.summarize(runs)
}
