package config

import "testing"

// FromProject (#473) names only a key whose value came from the project
// file: not one the user file, the policy or a flag set, not one the
// project left alone, and not a --config file, which replaces the project
// file.
func TestFromProject(t *testing.T) {
	user := &File{Name: "user.yaml", Data: []byte("budget:\n  max_calls: 900\n  max_tokens: 9000000\n")}
	project := &File{Name: "creep.yaml", Data: []byte("budget:\n  max_calls: 100\n")}
	tests := []struct {
		name string
		in   Inputs
		key  string
		want bool
	}{
		{"lowered by the project", Inputs{User: user, Project: project}, "budget.max_calls", true},
		{"set by the user, untouched by the project", Inputs{User: user, Project: project}, "budget.max_tokens", false},
		{"default, untouched by the project", Inputs{User: user, Project: project}, "budget.max_seconds", false},
		{"no project file", Inputs{User: user}, "budget.max_calls", false},
		{"--config replaces the project file", Inputs{Explicit: project}, "budget.max_calls", false},
		{"a flag after the project wins", Inputs{User: user, Project: &File{Name: "creep.yaml", Data: []byte("log:\n  level: warn\n")}, Flags: []Flag{{Name: "--log-level", Key: "log.level", Value: "debug"}}}, "log.level", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Load(tt.in)
			if err != nil {
				t.Fatal(err)
			}
			if got := r.FromProject(tt.key); got != tt.want {
				t.Errorf("FromProject(%s) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}
