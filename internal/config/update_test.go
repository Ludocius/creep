package config

import (
	"strings"
	"testing"
)

// TestProjectCannotSetUpdate is the protection test of ADR 0047 part 3
// (threat model U5): the update check is off by default and only the
// operator's layers may turn it on or space it, never the scanned
// repository's creep.yaml, not even to "off" or to the value the operator
// set.
func TestProjectCannotSetUpdate(t *testing.T) {
	if u := Defaults().Update; u.Mode != "off" || u.EveryDays != 7 {
		t.Fatalf("default update = %+v, want off every 7 days", u)
	}
	project := map[string]string{
		"update.mode":       "update:\n  mode: auto\n",
		"update.every_days": "update:\n  every_days: 1\n",
	}
	operator := "update:\n  mode: auto\n  every_days: 1\n"
	for key, yaml := range project {
		for name, in := range map[string]Inputs{
			"alone":      {Project: file("creep.yaml", yaml)},
			"after user": {User: file("u", operator), Project: file("creep.yaml", yaml)},
			"to off":     {User: file("u", operator), Project: file("creep.yaml", "update:\n  mode: off\n")},
		} {
			_, err := Load(in)
			if err == nil || !strings.Contains(err.Error(), "cannot be set in the project file") {
				t.Errorf("%s, %s: err = %v, want refused", key, name, err)
			}
		}
	}
	for name, in := range map[string]Inputs{
		"user":     {User: file("u", operator)},
		"--config": {Explicit: file("c", operator)},
		"policy":   {Policy: file("p", policyDefaults(operator))},
	} {
		r, err := Load(in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if u := r.Config.Update; u.Mode != "auto" || u.EveryDays != 1 {
			t.Errorf("%s: update = %+v", name, u)
		}
	}
}

// TestUpdateValuesChecked refuses an unknown mode and a period out of range.
func TestUpdateValuesChecked(t *testing.T) {
	for _, yaml := range []string{
		"update:\n  mode: always\n",
		"update:\n  mode: none\n",
		"update:\n  every_days: 0\n",
		"update:\n  every_days: 366\n",
		"update:\n  every_days: -1\n",
	} {
		if _, err := Load(Inputs{User: file("u", yaml)}); err == nil || !strings.Contains(err.Error(), "update.") {
			t.Errorf("%q: err = %v, want refused", yaml, err)
		}
	}
}
