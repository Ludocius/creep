package ciscripts

import (
	"strings"
	"testing"
)

// TestTestShardFailsOverTimeShare (#607): a go test process that reports a
// package time over 60 % of the -timeout fails the shard and names the
// package, whether it is a split part (internal/redact) or in the shared
// call (cmd/creep), in any -timeout form go test reads; a time at the share
// passes, -timeout 0 turns the check off, and a -timeout the script cannot
// read fails before any test runs, so the check never silently skips.
func TestTestShardFailsOverTimeShare(t *testing.T) {
	full := module + "/cmd/creep " + module + "/internal/redact " + module + "/internal/reader " + module + "/internal/gateway " + module + "/internal/calibrate " + module + "/internal/sandbox " + cliPackage
	tests := []struct {
		name, shard, slow, secs string
		timeout                 []string
		wantCode                int
		wantOut                 string
	}{
		{"under the share", "1", redactPackage, "359.999", []string{"-timeout", "10m"}, 0, ""},
		{"at the share", "1", redactPackage, "360.000", []string{"-timeout", "10m"}, 0, ""},
		{"split part over", "1", redactPackage, "360.001", []string{"-timeout", "10m"}, 1, redactPackage + " took 360.001s"},
		{"calibrate part over", "all", calibratePackage, "400.000", []string{"-timeout", "10m"}, 1, calibratePackage + " took 400.000s"},
		{"shared call over", "2", module + "/cmd/creep", "361.500", []string{"-timeout", "10m"}, 1, module + "/cmd/creep took 361.500s"},
		{"cli part over", "2", cliPackage, "500.000", []string{"-timeout", "10m"}, 1, cliPackage + " took"},
		{"default timeout is 10m", "1", redactPackage, "360.001", nil, 1, "the 600s -timeout"},
		{"equals form", "1", redactPackage, "54.001", []string{"-timeout=90s"}, 1, "the 90s -timeout"},
		{"double dash form", "1", redactPackage, "54.001", []string{"--timeout", "90s"}, 1, "the 90s -timeout"},
		{"compound duration", "1", redactPackage, "3240.000", []string{"-timeout", "1h30m"}, 0, ""},
		{"compound duration over", "1", redactPackage, "3240.001", []string{"-timeout", "1h30m"}, 1, "the 5400s -timeout"},
		{"timeout off", "1", redactPackage, "99999.000", []string{"-timeout", "0"}, 0, ""},
		{"fractional timeout refused", "1", redactPackage, "1.000", []string{"-timeout", "1.5m"}, 2, `cannot read -timeout "1.5m"`},
		{"millisecond timeout refused", "1", redactPackage, "1.000", []string{"-timeout", "10ms"}, 2, `cannot read -timeout "10ms"`},
		{"empty timeout refused", "1", redactPackage, "1.000", []string{"-timeout="}, 2, `cannot read -timeout ""`},
		{"garbage timeout refused", "1", redactPackage, "1.000", []string{"-timeout", "10m;id"}, 2, "cannot read -timeout"},
		{"overlong timeout refused", "1", redactPackage, "1.000", []string{"-timeout", "9999999999999999999s"}, 2, "cannot read -timeout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"FAKE_PKGS": full, "FAKE_SLOW": tt.slow, "FAKE_TIME": tt.secs}
			r, calls := runShardWith(t, env, append([]string{tt.shard, "-count=1"}, tt.timeout...)...)
			if r.code != tt.wantCode || !strings.Contains(r.out, tt.wantOut) {
				t.Fatalf("exit %d, want %d with %q: %s", r.code, tt.wantCode, tt.wantOut, r.out)
			}
			if tt.wantCode == 0 && strings.Contains(r.out, "took") {
				t.Errorf("a passing run reported a slow package: %s", r.out)
			}
			if (tt.wantCode == 2) != (len(calls) == 0) {
				t.Errorf("%d go test calls with exit %d; only an unreadable -timeout may stop them all", len(calls), r.code)
			}
		})
	}
}
