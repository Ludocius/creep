package main

import (
	"strings"
	"testing"
)

// The tester and auditor rate by the review template's severity floors
// (ADR 0046): dropping or bending the rule in either definition, or the
// floor sentence in the template, fails the guard. The pentester's scope
// is unchanged, so it is not required there.
func TestCheckPolicySeverityRubric(t *testing.T) {
	const tester, auditor, pentester, template = ".claude/agents/tester.md", ".claude/agents/auditor.md", ".claude/agents/pentester.md", "docs/review-template.md"
	floor := "A severity floor is the least a confirmed defect of that kind is rated."
	tests := []struct {
		name, file, content string
		want                bool
	}{
		{"tester complete", tester, policyContent(requiredPolicy[tester]), false},
		{"tester without rubric", tester, policyContent(dropPhrase(requiredPolicy[tester], severityRubric)), true},
		{"tester floor clause cut", tester, policyContent(swapPhrase(requiredPolicy[tester], severityRubric, "Rate each finding with the severity rubric in docs/review-template.md.")), true},
		{"tester may go below floor", tester, policyContent(swapPhrase(requiredPolicy[tester], severityRubric, strings.Replace(severityRubric, "never below", "usually not below", 1))), true},
		{"tester rubric in comment", tester, policyContent(swapPhrase(requiredPolicy[tester], severityRubric, "<!-- "+severityRubric+" -->")), true},
		{"auditor complete", auditor, policyContent(requiredPolicy[auditor]), false},
		{"auditor without rubric", auditor, policyContent(reviewerRules), true},
		{"auditor rubric as link definition", auditor, policyContent(reviewerRules) + "\n[//]: # (" + severityRubric + ")", true},
		{"pentester needs no rubric", pentester, policyContent(requiredPolicy[pentester]), false},
		{"template without floor", template, without(template, floor), true},
		{"template floor in comment", template, without(template, floor) + "\n<!-- " + floor + " -->", true},
		{"template without crafted-repository bullet", template, without(template, notLowered[0]), true},
		{"template without loaded-machine bullet", template, without(template, notLowered[1]), true},
		{"template without named-check bullet", template, without(template, notLowered[2]), true},
		{"template loaded-machine bullet weakened", template, without(template, notLowered[1]) + "\n" + strings.Replace(notLowered[1], "is the defect", "may be the defect", 1), true},
		{"template bullet with clause appended", template, without(template, notLowered[0]) + "\n" + notLowered[0] + " Unless the attacker is unlikely.", true},
		{"template bullet indented", template, without(template, notLowered[2]) + "\n  " + notLowered[2], true},
		{"template bullet inside a paragraph", template, without(template, notLowered[1]) + "\nSee: " + notLowered[1], true},
		{"template bullet trailing space", template, without(template, notLowered[1]) + "\n" + notLowered[1] + " \t", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := policyReports(t, tt.file, tt.content, tt.file); got != tt.want {
				t.Fatalf("%s reported %v, want %v", tt.file, got, tt.want)
			}
		})
	}
}

// notLowered are the template's arguments that never lower a floor, in the
// order requiredPolicy pins them after the floor sentence.
var notLowered = requiredPolicy["docs/review-template.md"][3:]

// The committed rubric keeps a floor for each invariant and result honesty
// (#727 acceptance criterion 1) and both worked examples from the #717 eval.
func TestSeverityRubricFloors(t *testing.T) {
	floors := rubricFloors(t, readRepoFile(t, "docs/review-template.md"))
	tests := []struct {
		anchor, want string
	}{
		{"Invariant 4, A4", "Critical"},
		{"Invariant 2, A1, A2, A6, R10", "High"},
		{"Invariants 1 and 5", "High"},
		{"Invariant 3, R1, M2", "High"},
		{"A5, result honesty", "High"},
		{"A5, ADR 0007", "High"},
		{"R4, R5", "High"},
		{"A3, M6", "High"},
	}
	for _, tt := range tests {
		if got, ok := floors[tt.anchor]; !ok || got != tt.want {
			t.Errorf("rubric floor for %q is %q (present %v), want %q", tt.anchor, got, ok, tt.want)
		}
	}
	rubric := readRepoFile(t, "docs/review-template.md")
	if len(notLowered) != 3 {
		t.Fatalf("requiredPolicy pins %d arguments that never lower a floor, want 3", len(notLowered))
	}
	for _, argument := range notLowered {
		if !strings.Contains(rubric, argument) {
			t.Errorf("rubric lacks the argument %q", argument)
		}
	}
	for _, example := range []string{"**#702, wall-clock redaction cap: High.**", "**#591, blank literal: High.**"} {
		if !strings.Contains(rubric, example) {
			t.Errorf("rubric lacks the worked example %q", example)
		}
	}
}

// rubricFloors maps each anchor cell of the rubric table to its floor.
func rubricFloors(t *testing.T, doc string) map[string]string {
	t.Helper()
	_, section, ok := strings.Cut(doc, "\n## Severity rubric\n")
	if !ok {
		t.Fatal("docs/review-template.md has no Severity rubric section")
	}
	floors := map[string]string{}
	for _, line := range strings.Split(section, "\n") {
		cells := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		if !strings.HasPrefix(line, "|") || len(cells) != 3 {
			continue
		}
		floors[strings.TrimSpace(cells[2])] = strings.TrimSpace(cells[1])
	}
	return floors
}

func dropPhrase(phrases []string, phrase string) []string {
	var rest []string
	for _, p := range phrases {
		if p != phrase {
			rest = append(rest, p)
		}
	}
	return rest
}

func swapPhrase(phrases []string, phrase, with string) []string {
	return append(dropPhrase(phrases, phrase), with)
}
