package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/bench"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
)

// Acceptance (#751): --corpus picks the bench's corpus set, and the results
// name it with its own digest, so a baseline compares only with a run of
// the same set. Only bench takes the flag, and only a set it knows. A
// replay's exit is judged by benchExitProblem.
func TestBenchCorpusFlag(t *testing.T) {
	fix, err := bench.Published()
	if err != nil {
		t.Fatal(err)
	}
	recorded := publishedBenchResults(t)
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
		code   int    // of a refused flag; a replay's is benchExitProblem's
		set    string // the results' corpus set; "" when none is printed
		digest string
		cases  int
		stderr string
	}{
		{"default is the full corpus", []string{"bench", "--replay", "--format", "json"}, 0, bench.SetFull, fullDigest, 30, ""},
		{"full", []string{"bench", "--replay", "--corpus", "full", "--format", "json"}, 0, bench.SetFull, fullDigest, 30, ""},
		{"half", []string{"bench", "--replay", "--corpus=half", "--format", "json"}, 0, bench.SetHalf, halfDigest, 15, ""},
		{"unknown set", []string{"bench", "--replay", "--corpus", "quarter"}, exitcode.ConfigError, "", "", 0, "invalid --corpus"},
		{"empty set", []string{"bench", "--replay", "--corpus="}, exitcode.ConfigError, "", "", 0, "invalid --corpus"},
		{"not a bench flag", []string{"scan", "--corpus", "half", "."}, exitcode.ConfigError, "", "", 0, "--corpus chooses the bench corpus set, not one for scan"},
		{"default value elsewhere is still refused", []string{"version", "--corpus", "full"}, exitcode.ConfigError, "", "", 0, "not one for version"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, stderr := run(tt.args...)
			if tt.set == "" {
				if code != tt.code || !strings.Contains(stderr, tt.stderr) {
					t.Fatalf("exit %d, stderr %q; want %d and %q", code, stderr, tt.code, tt.stderr)
				}
				return
			}
			if !benchFinished(code) {
				t.Fatalf("exit %d, stderr %q; want results", code, stderr)
			}
			var res bench.Results
			if err := json.Unmarshal([]byte(out), &res); err != nil {
				t.Fatal(err)
			}
			if res.Corpus.Set != tt.set || res.Corpus.SHA256 != tt.digest || res.Corpus.Cases != tt.cases {
				t.Fatalf("corpus %+v, want set %s, %d cases, digest %s", res.Corpus, tt.set, tt.cases, tt.digest)
			}
			if err := benchExitProblem(fix.Synthesized, recorded, res, code); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// publishedBenchResults reads docs/bench/results.json, what the published
// fixture replays to on the full corpus (TestBenchPublished).
func publishedBenchResults(t *testing.T) bench.Results {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(publishedResultsDir, "results.json"))
	if err != nil {
		t.Fatal(err)
	}
	var res bench.Results
	if err := json.Unmarshal(data, &res); err != nil {
		t.Fatal(err)
	}
	return res
}

// benchExitProblem reports a replay whose exit is not the one the published
// fixture calls for. The oracle's replies (synthesized) must finish every
// run and exit 0. A live model's may leave runs incomplete, and then the
// exit is 4 only when the results count such runs, as many per tier as
// recorded on the full corpus and no more than that on the half, which is
// part of it.
func benchExitProblem(synthesized bool, recorded, got bench.Results, code int) error {
	if synthesized && code != exitcode.OK {
		return fmt.Errorf("exit %d from the synthesized fixture, want %d", code, exitcode.OK)
	}
	if len(got.Tiers) == 0 || len(got.Tiers) != len(recorded.Tiers) {
		return fmt.Errorf("%d tiers, recorded %d", len(got.Tiers), len(recorded.Tiers))
	}
	want := exitcode.OK
	for i, tier := range got.Tiers {
		n, limit := tier.IncompleteRuns, recorded.Tiers[i].IncompleteRuns
		if n > limit || (n != limit && got.Corpus.SetName() == bench.SetFull) {
			return fmt.Errorf("tier %s: %d incomplete runs in set %s, recorded %d in the full corpus", tier.Tier, n, got.Corpus.SetName(), limit)
		}
		if n > 0 {
			want = exitcode.Incomplete
		}
	}
	if code != want {
		return fmt.Errorf("exit %d, want %d for these results", code, want)
	}
	return nil
}

func TestBenchExitProblem(t *testing.T) {
	results := func(set string, incomplete ...int) bench.Results {
		res := bench.Results{Corpus: bench.CorpusInfo{Set: set}}
		for i, n := range incomplete {
			res.Tiers = append(res.Tiers, bench.TierResult{Tier: bench.Tiers()[i], IncompleteRuns: n})
		}
		return res
	}
	clean, weak := results(bench.SetFull, 0, 0, 0), results(bench.SetFull, 9, 0, 4)
	tests := []struct {
		name          string
		synthesized   bool
		recorded, got bench.Results
		code          int
		ok            bool
	}{
		{"synthesized, complete", true, clean, clean, exitcode.OK, true},
		{"synthesized, exit 4 with the runs recorded", true, weak, weak, exitcode.Incomplete, false},
		{"synthesized, exit 4 with none counted", true, clean, clean, exitcode.Incomplete, false},
		{"live, complete", false, clean, clean, exitcode.OK, true},
		{"live, incomplete as recorded", false, weak, weak, exitcode.Incomplete, true},
		{"live, exit 4 with none counted", false, clean, clean, exitcode.Incomplete, false},
		{"live, exit 0 with incomplete runs", false, weak, weak, exitcode.OK, false},
		{"live, another exit", false, weak, weak, exitcode.ModelOrSandbox, false},
		{"live, more than recorded", false, weak, results(bench.SetFull, 9, 1, 4), exitcode.Incomplete, false},
		{"live, fewer than recorded", false, weak, results(bench.SetFull, 8, 0, 4), exitcode.Incomplete, false},
		{"live half, part of the recorded runs", false, weak, results(bench.SetHalf, 5, 0, 0), exitcode.Incomplete, true},
		{"live half, all its runs complete", false, weak, results(bench.SetHalf, 0, 0, 0), exitcode.OK, true},
		{"live half, a tier the full corpus completed", false, weak, results(bench.SetHalf, 5, 1, 0), exitcode.Incomplete, false},
		{"live, a tier missing", false, weak, results(bench.SetFull, 9, 0), exitcode.Incomplete, false},
		{"live, no tier", false, results(bench.SetFull), results(bench.SetFull), exitcode.OK, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := benchExitProblem(tt.synthesized, tt.recorded, tt.got, tt.code); (err == nil) != tt.ok {
				t.Fatalf("benchExitProblem = %v, want ok %t", err, tt.ok)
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
