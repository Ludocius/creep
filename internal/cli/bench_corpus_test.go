package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/bench"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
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

// Acceptance (#755): the notice before a live run counts the corpus files
// the run sends at each tier. Both sets hold safe-only cases, which have
// one file, not two.
func TestBenchNoticeCountsFilesSent(t *testing.T) {
	for _, set := range bench.Sets() {
		t.Run(set, func(t *testing.T) {
			cfg := scanRepo(t, nil, "")
			corpus, err := bench.Corpus()
			if err != nil {
				t.Fatal(err)
			}
			cases, err := bench.Select(corpus, set)
			if err != nil {
				t.Fatal(err)
			}
			oracle := &benchOracle{cases: cases}
			sent := map[string]int{} // discovery requests that showed each file
			deps := scanDeps{connect: func(*config.Resolved, string, io.Writer) (modelLink, error) {
				send := func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
					for _, file := range oracle.filesIn(userContent(c.Payload)) {
						sent[file]++
					}
					return oracle.send(ctx, c)
				}
				return modelLink{send: send, close: func() error { return nil }}, nil
			}}
			code, _, stderr := runScanWith(deps, "bench", "--corpus", set, "--config", cfg)
			if code != exitcode.OK {
				t.Fatalf("exit %d, stderr %q", code, stderr)
			}
			if len(sent) == 0 || len(sent) >= 2*len(cases) {
				t.Fatalf("%d files sent of %d cases: want a set with a safe-only case", len(sent), len(cases))
			}
			for file, n := range sent {
				if n != len(bench.Tiers()) {
					t.Errorf("%s sent in %d discovery requests, want one per tier", file, n)
				}
			}
			if want := fmt.Sprintf("sends %d corpus files,", len(sent)); !strings.Contains(stderr, want) {
				t.Errorf("stderr %q, want %q", stderr, want)
			}
		})
	}
}
