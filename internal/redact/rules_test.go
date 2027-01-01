package redact

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/redact/rulefile"
)

// Bump these together with NOTICE (version, URL, hash) when re-vendoring
// rules/gitleaks.toml from a new gitleaks release.
const (
	gitleaksSHA256   = "e163e53b9e7e8a8511e77271e2b323ed057759542a6d988258afe3a1fa329caf"
	gitleaksRuleSpec = 222 // [[rules]] tables in the file
	gitleaksRegexes  = 221 // rules with a regex; pkcs12-file is path-only
	localRegexes     = 3   // rules in rules/local.toml
)

func TestVendoredRulesUnchanged(t *testing.T) {
	t.Parallel()
	sum := sha256.Sum256(gitleaksTOML)
	if got := hex.EncodeToString(sum[:]); got != gitleaksSHA256 {
		t.Fatalf("rules/gitleaks.toml sha256 = %s, want %s (re-vendor and update NOTICE)", got, gitleaksSHA256)
	}
}

func TestVendoredRulesCount(t *testing.T) {
	t.Parallel()
	specs, err := rulefile.Parse(rulefile.File{Name: "rules/gitleaks.toml", Data: gitleaksTOML})
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != gitleaksRuleSpec {
		t.Errorf("parsed %d rules, want %d", len(specs), gitleaksRuleSpec)
	}
	rules, err := defaultRules()
	if err != nil {
		t.Fatal(err)
	}
	if want := gitleaksRegexes + localRegexes; len(rules) != want {
		t.Errorf("compiled %d rules, want %d (none may be skipped for RE2)", len(rules), want)
	}
}

func TestRuleSecretGroup(t *testing.T) {
	t.Parallel()
	rules, err := defaultRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rules {
		if r.label == "SECRET_SONAR_API_TOKEN" && r.secretGroup != 2 {
			t.Errorf("sonar secretGroup = %d, want 2", r.secretGroup)
		}
	}
}

// No rule may match inside a marker; otherwise redacting text that quotes a
// marker could mangle it.
func TestMarkersMatchNoRule(t *testing.T) {
	t.Parallel()
	rules, err := defaultRules()
	if err != nil {
		t.Fatal(err)
	}
	labels := []string{"PII_EMAIL", "PII_CARD", "PII_US_SSN", "PII_ES_DNI", "PII_ES_NIE", "PII_BR_CPF"}
	for _, r := range rules {
		labels = append(labels, r.label)
	}
	for _, label := range labels {
		text := "x = <" + label + "_12>\n"
		for _, r := range rules {
			if got := r.find(text); len(got) > 0 {
				t.Errorf("rule %s matches marker %q", r.label, text)
			}
		}
		for _, d := range slices.Concat(piiDetectors, credentialDetectors) {
			if got := d.scan(text); len(got) > 0 {
				t.Errorf("detector %s matches marker %q", d.label, text)
			}
		}
	}
}

func TestCompileRulesErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, toml, want string
	}{
		{"bad regex", "[[rules]]\nid = \"a\"\nregex = '''(?<x'''\n", "t.toml: rule a: compile"},
		{"parse error names the file", "[[rules]]\nid = \"a\"\nbogus\n", "t.toml: line 3"},
		{"group out of range", "[[rules]]\nid = \"a\"\nregex = '''(x)'''\nsecretGroup = 2\n", "out of range"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := compileRules(rulefile.File{Name: "t.toml", Data: []byte(tc.toml)})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("compileRules error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestRuleAppliesOnKeyword(t *testing.T) {
	t.Parallel()
	tests := []struct {
		keywords []string
		lower    string
		want     bool
	}{
		{nil, "anything", true},
		{[]string{"akia"}, "x akiaq", true},
		{[]string{"akia", "asia"}, "nothing here", false},
	}
	for _, tc := range tests {
		if got := (secretRule{keywords: tc.keywords}).applies(tc.lower); got != tc.want {
			t.Errorf("applies(%v, %q) = %v, want %v", tc.keywords, tc.lower, got, tc.want)
		}
	}
}

func TestMarkerLabel(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"aws-access-token":     "AWS_ACCESS_TOKEN",
		"1password-secret-key": "1PASSWORD_SECRET_KEY",
	}
	for in, want := range tests {
		if got := markerLabel(in); got != want {
			t.Errorf("markerLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
