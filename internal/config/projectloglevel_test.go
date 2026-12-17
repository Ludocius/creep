package config

import (
	"strings"
	"testing"
)

// Protection (#714, ADR 0001, TB1): log.level now hides notices and
// warnings, so the scanned repository's creep.yaml may only make it
// louder than the layers before it; an operator layer and --log-level
// still set any level.
func TestProjectMayOnlyRaiseLogLevel(t *testing.T) {
	level := func(name, l string) *File { return file(name, "log:\n  level: "+l+"\n") }
	flag := func(l string) []Flag { return []Flag{{Name: "--log-level", Key: "log.level", Value: l}} }
	tests := []struct {
		name    string
		in      Inputs
		want    string // resolved log.level; "" when Load must fail
		wantErr string
	}{
		{"quieter than the default", Inputs{Project: level("creep.yaml", "warn")}, "", `cannot quiet "info" to "warn"`},
		{"error over the default", Inputs{Project: level("creep.yaml", "error")}, "", `cannot quiet "info" to "error"`},
		{"quieter than the user", Inputs{User: level("u", "debug"), Project: level("creep.yaml", "info")}, "", `(set by user "u")`},
		{"quieter even with a flag", Inputs{Project: level("creep.yaml", "error"), Flags: flag("debug")}, "", "cannot quiet"},
		{"equal to the default", Inputs{Project: level("creep.yaml", "info")}, "info", ""},
		{"louder", Inputs{Project: level("creep.yaml", "debug")}, "debug", ""},
		{"equal to a quiet user", Inputs{User: level("u", "error"), Project: level("creep.yaml", "error")}, "error", ""},
		{"louder than a quiet user", Inputs{User: level("u", "error"), Project: level("creep.yaml", "warn")}, "warn", ""},
		{"user may quiet", Inputs{User: level("u", "error")}, "error", ""},
		{"flag wins over a louder project", Inputs{Project: level("creep.yaml", "debug"), Flags: flag("error")}, "error", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Load(tt.in)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), "must not hide the operator's notices") {
					t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || r.Config.Log.Level != tt.want {
				t.Fatalf("Load = %v, level %q; want %q", err, r.Config.Log.Level, tt.want)
			}
		})
	}
}
