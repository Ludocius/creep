package main

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestGatewaySubpackagesNetReach (#746): a gateway subpackage reaches
// package net only through the imports netExceptions names for it.
func TestGatewaySubpackagesNetReach(t *testing.T) {
	mains := []string{"internal/gateway", "internal/gateway/gatewaytest", "internal/gateway/sigstore", "internal/gateway/sigstore/sub"}
	tests := []struct {
		name string
		edge string
		want []string
	}{
		{"the gateway itself", "internal/gateway>net/http", nil},
		{"sigstore through crypto/x509", "internal/gateway/sigstore>crypto/x509", nil},
		{"sigstore tests through crypto/x509", "internal/gateway/sigstore[test]>crypto/x509", nil},
		{"sigstore through expvar", "internal/gateway/sigstore>expvar", []string{"internal/gateway/sigstore reaches package net through expvar"}},
		{"sigstore tests through expvar", "internal/gateway/sigstore[test]>expvar", []string{"internal/gateway/sigstore reaches package net through expvar"}},
		{"sigstore subpackage through crypto/x509", "internal/gateway/sigstore/sub>crypto/x509", []string{"internal/gateway/sigstore/sub reaches package net through crypto/x509"}},
		{"gatewaytest through httptest", "internal/gateway/gatewaytest>net/http/httptest", nil},
		{"gatewaytest through expvar", "internal/gateway/gatewaytest>expvar", []string{"internal/gateway/gatewaytest reaches package net through expvar"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkgs := graph(mains, tt.edge, "net/http>net", "net/http/httptest>net/http", "crypto/x509>net", "expvar>net/http")
			assertMentions(t, checkNetReach(testMod, pkgs), tt.want)
		})
	}
}

// depguardRule is one rule of .golangci.yml's depguard settings.
type depguardRule struct {
	Files, Allow []string
	Deny         []struct{ Pkg string }
}

// TestDepguardNotLooserThanBudget (#746): the editor rules exempt only
// internal/gateway itself and the subpackages of netExceptions, one directory
// each, and allow those subpackages no network package beyond that list.
// Each broken case is the real file weakened in one place.
func TestDepguardNotLooserThanBudget(t *testing.T) {
	current := readRepoFile(t, ".golangci.yml")
	tests := []struct {
		name, old, new string
		wantLoose      bool
	}{
		{"current file", "", "", false},
		{"whole gateway tree exempt", `"!**/internal/gateway/*.go"`, `"!**/internal/gateway/**"`, true},
		{"sigstore exempt without a rule", `"!**/internal/gateway/*.go"`, `"!**/internal/gateway/sigstore/*.go"`, true},
		{"net/url as a prefix", "- net/url$", "- net/url", true},
		{"extra network package", "- net/url$", "- net/smtp$", true},
		{"subpackage rule drops a deny", "deny: *network-deny", "deny: []", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := strings.Replace(current, tt.old, tt.new, 1)
			if tt.wantLoose && data == current {
				t.Fatalf("broken fixture: .golangci.yml no longer holds %s", tt.old)
			}
			if got := looseDepguard(t, data); (len(got) > 0) != tt.wantLoose {
				t.Errorf("loose = %q, want loose: %v", got, tt.wantLoose)
			}
		})
	}
}

// looseDepguard lists what the depguard rules let through and budget does not.
func looseDepguard(t *testing.T, data string) []string {
	t.Helper()
	var cfg struct {
		Linters struct {
			Settings struct {
				Depguard struct{ Rules map[string]depguardRule }
			}
		}
	}
	if err := yaml.Unmarshal([]byte(data), &cfg); err != nil {
		t.Fatal(err)
	}
	rules := cfg.Linters.Settings.Depguard.Rules
	base, ok := rules["network-only-in-gateway"]
	if !ok {
		t.Fatal(".golangci.yml has no depguard rule network-only-in-gateway")
	}
	loose := []string{}
	for _, f := range base.Files {
		glob, exempt := strings.CutPrefix(f, "!")
		if !exempt || glob == "**/"+gatewayDir+"/*.go" {
			continue
		}
		pkg := strings.TrimSuffix(strings.TrimPrefix(glob, "**/"), "/*.go")
		if len(netExceptions[pkg]) == 0 || !ruleHolds(rules, base, glob, netExceptions[pkg]) {
			loose = append(loose, f)
		}
	}
	return loose
}

// ruleHolds reports a rule for exactly glob that denies all base denies and
// allows only base's allowances and the exact packages of allowed.
func ruleHolds(rules map[string]depguardRule, base depguardRule, glob string, allowed []string) bool {
	for _, r := range rules {
		if !slices.Equal(r.Files, []string{glob}) || !slices.Equal(r.Deny, base.Deny) {
			continue
		}
		extra := slices.DeleteFunc(slices.Clone(r.Allow), func(a string) bool {
			pkg, exact := strings.CutSuffix(a, "$")
			return slices.Contains(base.Allow, a) || exact && slices.Contains(allowed, pkg)
		})
		return len(extra) == 0
	}
	return false
}
