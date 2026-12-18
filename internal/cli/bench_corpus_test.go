package cli

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/bench"
	"github.com/Ludocius/creep/internal/exitcode"
)

// Acceptance (#751): --corpus picks the bench's corpus set, and the results
// name it with its own digest, so a baseline compares only with a run of
// the same set. Only bench takes the flag, and only a set it knows.
func TestBenchCorpusFlag(t *testing.T) {
	halfDigest, err := bench.SetDigest(bench.SetHalf)
	if err != nil {
		t.Fatal(err)
	}
	fullDigest, err := bench.Digest()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name   string
		args   []string
		code   int
		set    string // the results' corpus set; "" when none is printed
		digest string
		cases  int
		stderr string
	}{
		{"default is the full corpus", []string{"bench", "--replay", "--format", "json"}, exitcode.OK, bench.SetFull, fullDigest, 30, ""},
		{"full", []string{"bench", "--replay", "--corpus", "full", "--format", "json"}, exitcode.OK, bench.SetFull, fullDigest, 30, ""},
		{"half", []string{"bench", "--replay", "--corpus=half", "--format", "json"}, exitcode.OK, bench.SetHalf, halfDigest, 15, ""},
		{"unknown set", []string{"bench", "--replay", "--corpus", "quarter"}, exitcode.ConfigError, "", "", 0, "invalid --corpus"},
		{"empty set", []string{"bench", "--replay", "--corpus="}, exitcode.ConfigError, "", "", 0, "invalid --corpus"},
		{"not a bench flag", []string{"scan", "--corpus", "half", "."}, exitcode.ConfigError, "", "", 0, "--corpus chooses the bench corpus set, not one for scan"},
		{"default value elsewhere is still refused", []string{"version", "--corpus", "full"}, exitcode.ConfigError, "", "", 0, "not one for version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, stderr := run(tt.args...)
			if code != tt.code || !strings.Contains(stderr, tt.stderr) {
				t.Fatalf("exit %d, stderr %q; want %d and %q", code, stderr, tt.code, tt.stderr)
			}
			if tt.set == "" {
				return
			}
			var res bench.Results
			if err := json.Unmarshal([]byte(out), &res); err != nil {
				t.Fatal(err)
			}
			if res.Corpus.Set != tt.set || res.Corpus.SHA256 != tt.digest || res.Corpus.Cases != tt.cases {
				t.Fatalf("corpus %+v, want set %s, %d cases, digest %s", res.Corpus, tt.set, tt.cases, tt.digest)
			}
		})
	}
}
