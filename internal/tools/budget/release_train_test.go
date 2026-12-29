package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// releaseAppID is the release App (PACKAGE_APP_ID, ADR 0040).
const releaseAppID = 6058294

// tagActor is one bypass actor of a ruleset.
type tagActor struct {
	ID   int    `json:"actor_id"`
	Type string `json:"actor_type"`
	Mode string `json:"bypass_mode"`
}

// bypassActors returns the bypass list of an active ruleset.
func bypassActors(ruleset string) ([]tagActor, error) {
	var r struct {
		Enforcement string     `json:"enforcement"`
		Actors      []tagActor `json:"bypass_actors"`
	}
	if err := json.Unmarshal([]byte(ruleset), &r); err != nil {
		return nil, err
	}
	if r.Enforcement != "active" {
		return nil, fmt.Errorf("enforcement %q, want active", r.Enforcement)
	}
	return r.Actors, nil
}

// tagCreatorProblem says why a release-tag-creation ruleset lets anyone but
// the admin role create v* tags, or "".
func tagCreatorProblem(ruleset string) string {
	actors, err := bypassActors(ruleset)
	if err != nil {
		return err.Error()
	}
	if slices.ContainsFunc(actors, func(a tagActor) bool { return a.ID == releaseAppID }) {
		return "the release App may create v* tags, on any commit in the repository and so with another release.yml (the probe of #795); ADR 0048 leaves them to the admins"
	}
	if want := []tagActor{{5, "RepositoryRole", "always"}}; !slices.Equal(actors, want) {
		return fmt.Sprintf("bypass actors %v, want the admin role only", actors)
	}
	return tagRuleProblem(ruleset, "creation")
}

// tagMoverProblem says why a release-tags ruleset lets anyone move or delete
// a v* tag, or "".
func tagMoverProblem(ruleset string) string {
	actors, err := bypassActors(ruleset)
	if err != nil {
		return err.Error()
	}
	if len(actors) != 0 {
		return fmt.Sprintf("bypass actors %v, want none", actors)
	}
	return tagRuleProblem(ruleset, "update", "deletion")
}

// tagRuleProblem says why a ruleset would not apply the wanted rules to every
// v* tag, or "": then its bypass list protects nothing.
func tagRuleProblem(ruleset string, want ...string) string {
	var r struct {
		Target     string `json:"target"`
		Conditions struct {
			RefName struct {
				Include []string `json:"include"`
				Exclude []string `json:"exclude"`
			} `json:"ref_name"`
		} `json:"conditions"`
		Rules []struct {
			Type string `json:"type"`
		} `json:"rules"`
	}
	if err := json.Unmarshal([]byte(ruleset), &r); err != nil {
		return err.Error()
	}
	var rules []string
	for _, rule := range r.Rules {
		rules = append(rules, rule.Type)
	}
	for _, rule := range want {
		if !slices.Contains(rules, rule) {
			return fmt.Sprintf("no %s rule", rule)
		}
	}
	refs := r.Conditions.RefName
	switch {
	case r.Target != "tag":
		return fmt.Sprintf("target %q, want tag", r.Target)
	case !slices.Equal(refs.Include, []string{"refs/tags/v*"}):
		return fmt.Sprintf("include %q, want refs/tags/v* only", refs.Include)
	case len(refs.Exclude) != 0:
		return fmt.Sprintf("exclude %q, want none", refs.Exclude)
	}
	return ""
}

// Protection (#775, #792 P1, #795, ADR 0048): only admins may create v* tags,
// no App.
func TestReleaseTagCreators(t *testing.T) {
	creation := readRepoFile(t, ".github/rulesets/release-tag-creation.json")
	if problem := tagCreatorProblem(creation); problem != "" {
		t.Fatalf("release-tag-creation: %s", problem)
	}
	admin := `{ "actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always" }`
	if strings.Count(creation, admin) != 1 {
		t.Fatalf("release-tag-creation.json lacks %s", admin)
	}
	for _, tt := range []struct{ name, old, repl, want string }{
		{"the release App", admin, admin + `, { "actor_id": 6058294, "actor_type": "Integration", "bypass_mode": "always" }`, "leaves them to the admins"},
		{"another App", admin, admin + `, { "actor_id": 7, "actor_type": "Integration", "bypass_mode": "always" }`, "admin role only"},
		{"the write role instead of admin", admin, strings.Replace(admin, "5", "4", 1), "admin role only"},
		{"nobody", admin, "", "admin role only"},
		{"not enforced", `"active"`, `"disabled"`, "enforcement"},
		{"no creation rule", `{ "type": "creation" }`, "", "no creation rule"},
		{"another rule instead of creation", `"type": "creation"`, `"type": "deletion"`, "no creation rule"},
		{"branches, not tags", `"target": "tag"`, `"target": "branch"`, "want tag"},
		{"another pattern", "refs/tags/v*", "refs/tags/x*", "include"},
		{"a second pattern", `"refs/tags/v*"`, `"refs/tags/v*", "refs/tags/x*"`, "include"},
		{"no pattern", `"refs/tags/v*"`, "", "include"},
		{"an excluded tag", `"exclude": []`, `"exclude": ["refs/tags/v0*"]`, "exclude"},
		{"not JSON", "{", "", "invalid character"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(creation, tt.old) {
				t.Fatalf("release-tag-creation.json lacks %q", tt.old)
			}
			if problem := tagCreatorProblem(strings.Replace(creation, tt.old, tt.repl, 1)); !strings.Contains(problem, tt.want) {
				t.Fatalf("problem %q, want one naming %q", problem, tt.want)
			}
		})
	}
}

// Protection (#775, #792 P5, ADR 0048): nobody, admins included, may move or
// delete a v* tag.
func TestReleaseTagsNeverMove(t *testing.T) {
	tags := readRepoFile(t, ".github/rulesets/release-tags.json")
	if problem := tagMoverProblem(tags); problem != "" {
		t.Fatalf("release-tags: %s", problem)
	}
	for _, tt := range []struct{ name, old, repl, want string }{
		{"an admin bypass", `"bypass_actors": []`, `"bypass_actors": [{ "actor_id": 5, "actor_type": "RepositoryRole", "bypass_mode": "always" }]`, "want none"},
		{"not enforced", `"active"`, `"disabled"`, "enforcement"},
		{"no update rule", `{ "type": "update" },`, "", "no update rule"},
		{"no deletion rule", `{ "type": "deletion" },`, "", "no deletion rule"},
		{"branches, not tags", `"target": "tag"`, `"target": "branch"`, "want tag"},
		{"another pattern", "refs/tags/v*", "refs/tags/x*", "include"},
		{"no pattern", `"refs/tags/v*"`, "", "include"},
		{"an excluded tag", `"exclude": []`, `"exclude": ["refs/tags/v0*"]`, "exclude"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(tags, tt.old) {
				t.Fatalf("release-tags.json lacks %q", tt.old)
			}
			if problem := tagMoverProblem(strings.Replace(tags, tt.old, tt.repl, 1)); !strings.Contains(problem, tt.want) {
				t.Fatalf("problem %q, want one naming %q", problem, tt.want)
			}
		})
	}
}
