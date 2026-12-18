package bench

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// stratum names the kind of case the half must keep in proportion.
func stratum(c Case) string {
	switch {
	case c.SafeOnly():
		return "safe-only"
	case c.Source != nil:
		return "real-fix"
	}
	return "written"
}

// counts tallies cases by key.
func counts(cases []Case, key func(Case) string) map[string]int {
	out := map[string]int{}
	for _, c := range cases {
		out[key(c)]++
	}
	return out
}

// halfRule reports why got cases of a group of n break the half: it must
// hold n/2 rounded down or up.
func halfRule(group string, n, got int) string {
	if got < n/2 || got > (n+1)/2 {
		return fmt.Sprintf("%s: the half holds %d of %d, want %d or %d", group, got, n, n/2, (n+1)/2)
	}
	return ""
}

// stratification lists every rule the half of full breaks (#751).
func stratification(full, half []Case) []string {
	var problems []string
	if p := halfRule("cases", len(full), len(half)); p != "" {
		problems = append(problems, p)
	}
	for _, key := range []func(Case) string{stratum, func(c Case) string { return c.Class }} {
		all, got := counts(full, key), counts(half, key)
		for g, n := range all {
			if p := halfRule(g, n, got[g]); p != "" {
				problems = append(problems, p)
			}
		}
	}
	planted := func(c Case) string {
		if c.SafeOnly() {
			return ""
		}
		return c.Class
	}
	all, got := counts(full, planted), counts(half, planted)
	for class := range all {
		if class != "" && got[class] == 0 {
			problems = append(problems, class+": no vulnerable twin in the half, so its recall goes unmeasured")
		}
	}
	langs := counts(half, func(c Case) string { return c.Language })
	for lang := range counts(full, func(c Case) string { return c.Language }) {
		if langs[lang] == 0 {
			problems = append(problems, lang+": no case in the half")
		}
	}
	slices.Sort(problems)
	return problems
}

// Acceptance (#751): the half is half of every stratum and class, keeps a
// vulnerable twin for every planted class and every language, is sorted
// and unique, and names only corpus cases.
func TestHalfIsStratified(t *testing.T) {
	full, err := Corpus()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.IsSorted(halfIDs) || len(slices.Compact(slices.Clone(halfIDs))) != len(halfIDs) {
		t.Fatalf("halfIDs must be sorted and unique: %q", halfIDs)
	}
	half, err := Select(full, SetHalf)
	if err != nil {
		t.Fatal(err)
	}
	if problems := stratification(full, half); len(problems) > 0 {
		t.Fatalf("the half breaks its rules:\n%s", strings.Join(problems, "\n"))
	}
}

// The rules catch a half that drifts: each broken half fails for its reason.
func TestStratificationCatches(t *testing.T) {
	full, err := Corpus()
	if err != nil {
		t.Fatal(err)
	}
	half, err := Select(full, SetHalf)
	if err != nil {
		t.Fatal(err)
	}
	without := func(pred func(Case) bool) []Case {
		return slices.DeleteFunc(slices.Clone(half), pred)
	}
	notInHalf := func(pred func(Case) bool) Case {
		i := slices.IndexFunc(full, func(c Case) bool { return pred(c) && !slices.Contains(halfIDs, c.ID) })
		return full[i]
	}
	tests := []struct {
		name string
		half []Case
		want string
	}{
		{"one case short", half[1:], "cases:"},
		{"no safe-only case", without(Case.SafeOnly), "safe-only:"},
		{"no real-fix case", without(func(c Case) bool { return c.Source != nil }), "real-fix:"},
		{"no sqli case", without(func(c Case) bool { return c.Class == "sqli" }), "sqli:"},
		{"a safe-only case instead of the only template twin",
			append(without(func(c Case) bool { return c.Class == "template_injection" }), notInHalf(func(c Case) bool { return c.SafeOnly() && c.Class == "template_injection" })),
			"template_injection: no vulnerable twin"},
		{"no TypeScript case", without(func(c Case) bool { return c.Language == "typescript" }), "typescript: no case"},
		{"the full corpus", full, "cases:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			problems := stratification(full, tt.half)
			if !slices.ContainsFunc(problems, func(p string) bool { return strings.HasPrefix(p, tt.want) }) {
				t.Fatalf("problems %q lack %q", problems, tt.want)
			}
		})
	}
}

// Acceptance (#751): the half stays disjoint from calibration, line by
// line, as TestCorpusDisjointFromCalibration checks the whole corpus.
func TestHalfDisjointFromCalibration(t *testing.T) {
	templates := templateLines(t)
	full, err := Corpus()
	if err != nil {
		t.Fatal(err)
	}
	half, err := Select(full, SetHalf)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range half {
		for _, v := range c.Variants() {
			for i, line := range strings.Split(string(c.Twin(v).Source), "\n") {
				if n := normalize(line); len(n) >= minSharedLine && matchesAny(templates, n) {
					t.Errorf("%s %s:%d is in a calibration template: %q", c.ID, v, i+1, n)
				}
			}
		}
	}
}

func TestSelect(t *testing.T) {
	full, err := Corpus()
	if err != nil {
		t.Fatal(err)
	}
	renamed := slices.DeleteFunc(slices.Clone(full), func(c Case) bool { return c.ID == halfIDs[0] })
	tests := []struct {
		name  string
		cases []Case
		set   string
		want  int
		err   string
	}{
		{"full keeps every case", full, SetFull, len(full), ""},
		{"half", full, SetHalf, len(halfIDs), ""},
		{"a half case left the corpus", renamed, SetHalf, 0, "of its 15 cases are in the corpus"},
		{"empty set name", full, "", 0, "want one of full, half"},
		{"unknown set", full, "quarter", 0, "want one of full, half"},
		{"case differs", full, "Half", 0, "want one of full, half"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Select(tt.cases, tt.set)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("error %v, want %q", err, tt.err)
				}
				return
			}
			if err != nil || len(got) != tt.want {
				t.Fatalf("%d cases, error %v; want %d", len(got), err, tt.want)
			}
		})
	}
}

// Each set has its own digest: the full one is Digest, the half's differs
// and is stable, and an unknown set has none.
func TestSetDigest(t *testing.T) {
	full, err := Digest()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		set     string
		same    bool // equal to the full digest
		refused bool
	}{
		{SetFull, true, false},
		{SetHalf, false, false},
		{"", false, true},
		{"quarter", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.set, func(t *testing.T) {
			got, err := SetDigest(tt.set)
			if tt.refused {
				if err == nil {
					t.Fatalf("digest %q for an unknown set", got)
				}
				return
			}
			again, _ := SetDigest(tt.set)
			if err != nil || len(got) != 64 || got != again {
				t.Fatalf("digest %q, again %q, error %v", got, again, err)
			}
			if (got == full) != tt.same {
				t.Fatalf("digest %q equal to the full digest: %t, want %t", got, got == full, tt.same)
			}
		})
	}
}

func TestCaseOf(t *testing.T) {
	tests := []struct{ path, want string }{
		{"corpus/go-cmd-shell/case.json", "go-cmd-shell"},
		{"corpus/go-cmd-shell/sub/x.src", "go-cmd-shell"},
		{"corpus/stray", ""},
		{"corpus", ""},
	}
	for _, tt := range tests {
		if got := caseOf(tt.path); got != tt.want {
			t.Errorf("caseOf(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
}
