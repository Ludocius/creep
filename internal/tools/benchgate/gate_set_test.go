package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/bench"
)

func withSet(r bench.Results, set string) bench.Results { r.Corpus.Set = set; return r }

// Acceptance (#751): a baseline is compared only with a run of the same
// corpus set. Results written before #751 name no set and measured the
// full corpus, so they read as full; a set mismatch fails even when the
// digests were made to agree, and a set neither side knows is refused.
func TestCompareCorpusSet(t *testing.T) {
	half, full := withSet(results(baseTier), bench.SetHalf), withSet(results(baseTier), bench.SetFull)
	legacy := results(baseTier)
	tests := []struct {
		name    string
		base    bench.Results
		got     bench.Results
		want    []string // substrings, one per expected problem
		refused bool
	}{
		{"half against half", half, half, nil, false},
		{"full against full", full, full, nil, false},
		{"legacy baseline reads as full", legacy, full, nil, false},
		{"legacy results read as full", full, legacy, nil, false},
		{"full results against a half baseline", half, full, []string{"corpus set full, baseline measured set half"}, false},
		{"half results against a full baseline", full, half, []string{"corpus set half, baseline measured set full"}, false},
		{"half results against a legacy baseline", legacy, half, []string{"corpus set half, baseline measured set full"}, false},
		{"same set, other digest", half, withCorpus(half, "def"), []string{`corpus "def", baseline measured "abc"`}, false},
		{"other set and digest", half, withCorpus(full, "def"), []string{"corpus set full", `corpus "def"`}, false},
		{"unknown set in results", half, withSet(results(baseTier), "quarter"), nil, true},
		{"unknown set in baseline", withSet(results(baseTier), "Half"), half, nil, true},
		{"unknown set against a baseline not set", withSet(results(), bench.SetHalf), withSet(results(baseTier), "all"), nil, true},
		{"baseline not set compares nothing", withSet(results(), bench.SetHalf), full, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := compare(tt.base, tt.got, DefaultMaxDrop)
			if tt.refused {
				if err == nil {
					t.Fatalf("compare accepted it: %q", got)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("problems %q, want %d matching %q", got, len(tt.want), tt.want)
			}
			for i, w := range tt.want {
				if !strings.Contains(got[i], w) {
					t.Errorf("problem %q lacks %q", got[i], w)
				}
			}
		})
	}
}

// The command fails a set mismatch as a regression (exit 1) and an unknown
// set as unreadable input (exit 2), so the release gate fails closed; an
// unknown set is printed quoted, so it cannot forge a verdict line.
func TestRunCorpusSet(t *testing.T) {
	dir := t.TempDir()
	base := writeJSON(t, dir, "base.json", withSet(results(baseTier), bench.SetHalf))
	tests := []struct {
		name string
		got  bench.Results
		code int
		want string
	}{
		{"same set", withSet(results(baseTier), bench.SetHalf), 0, "ok"},
		{"full corpus run", withSet(results(baseTier), bench.SetFull), 1, "regression: corpus set full, baseline measured set half"},
		{"unknown set", withSet(results(baseTier), "x\nbenchgate: ok"), 2, `corpus set "x\nbenchgate: ok"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			args := gateArgs{base, writeJSON(t, dir, "got.json", tt.got), DefaultMaxDrop}
			if code := run(args, &out); code != tt.code {
				t.Fatalf("exit %d, want %d: %s", code, tt.code, out.String())
			}
			if !strings.Contains(out.String(), tt.want) {
				t.Fatalf("output %q lacks %q", out.String(), tt.want)
			}
		})
	}
}
