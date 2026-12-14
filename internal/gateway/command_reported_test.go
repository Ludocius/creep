package gateway

import (
	"context"
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Protection (#561): a count a CLI prints is charged only when it is a
// possible bill for the bytes the gateway sent. Negative, overflowing,
// oversized and too-small counts are refused, so they fall back to the
// #488 bound and never charge less than an HTTP call of the same bytes.
func TestPlausibleCommandUsage(t *testing.T) {
	const capTokens = MaxCommandUsageTokens
	tests := []struct {
		name string
		u    Usage
		sent int
		want bool
	}{
		{"typical bill", Usage{InputTokens: 6457, OutputTokens: 45}, 3190, true},
		{"input exactly the sent bytes at the ratio", Usage{InputTokens: 200, OutputTokens: 1}, 900, true},
		{"input one under the ratio", Usage{InputTokens: 199, OutputTokens: 1}, 900, false},
		{"zero for a sent prompt", Usage{}, 900, false},
		{"zero output is allowed here", Usage{InputTokens: 9000}, 900, true},
		{"nothing sent, nothing billed", Usage{}, 0, true},
		{"negative input", Usage{InputTokens: -1, OutputTokens: 9000}, 0, false},
		{"negative output", Usage{InputTokens: 9000, OutputTokens: -1}, 0, false},
		{"most negative", Usage{InputTokens: math.MinInt, OutputTokens: math.MinInt}, 0, false},
		{"sum at the cap", Usage{InputTokens: capTokens - 5, OutputTokens: 5}, 900, true},
		{"sum one past the cap", Usage{InputTokens: capTokens - 5, OutputTokens: 6}, 900, false},
		{"input past the cap", Usage{InputTokens: capTokens + 1}, 900, false},
		{"output past the cap", Usage{InputTokens: 9000, OutputTokens: capTokens + 1}, 900, false},
		{"sum overflows int", Usage{InputTokens: math.MaxInt, OutputTokens: math.MaxInt}, 900, false},
		{"2^31-1 each", Usage{InputTokens: math.MaxInt32, OutputTokens: math.MaxInt32}, 900, false},
		{"huge payload above any count", Usage{InputTokens: capTokens}, math.MaxInt32, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := plausibleCommandUsage(tt.u, tt.sent); got != tt.want {
				t.Fatalf("plausibleCommandUsage(%+v, %d) = %v, want %v", tt.u, tt.sent, got, tt.want)
			}
		})
	}
}

// Acceptance and protection (#561): through Exec, a plausible count the
// CLI reports is what the result line, the Reply and the budget carry, not
// estimated, even past the reservation (a call the CLI answered in several
// turns is charged its whole bill, closing the #488 residual); a hostile
// or broken count is charged the #488 bound, marked estimated, never less.
func TestExecChargesReportedUsageOrTheBound(t *testing.T) {
	const o = CommandOverheadTokens
	payload := strings.Repeat("a", 900) // echoed back: 900 bytes each way
	bound := &Usage{InputTokens: 900 + o, OutputTokens: 900}
	usage := func(u Usage) func([]byte) (Usage, bool) {
		return func([]byte) (Usage, bool) { return u, true }
	}
	tests := []struct {
		name          string
		usage         func([]byte) (Usage, bool)
		want          *Usage
		wantEstimated bool
	}{
		{"plausible bill", usage(Usage{InputTokens: 6457, OutputTokens: 45}), &Usage{InputTokens: 6457, OutputTokens: 45}, false},
		{"several turns, past the reservation", usage(Usage{InputTokens: 120_000, OutputTokens: 4000}), &Usage{InputTokens: 120_000, OutputTokens: 4000}, false},
		{"zero", usage(Usage{}), bound, true},
		{"below the sent bytes", usage(Usage{InputTokens: 199, OutputTokens: 1}), bound, true},
		{"negative", usage(Usage{InputTokens: -1_000_000, OutputTokens: 9000}), bound, true},
		{"past the cap", usage(Usage{InputTokens: MaxCommandUsageTokens, OutputTokens: 1}), bound, true},
		{"overflow", usage(Usage{InputTokens: math.MaxInt, OutputTokens: math.MaxInt}), bound, true},
		{"parser found none", func([]byte) (Usage, bool) { return Usage{InputTokens: 9000}, false }, bound, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := runDir(t)
			b := roomyBudget(t)
			l := openBudgetLog(t, dir, b)
			c := fakeCommand(t, "echo", 10*time.Second)
			call := commandCall(c, payload)
			call.Usage = tt.usage
			r, err := l.Exec(context.Background(), c, call)
			if err != nil {
				t.Fatal(err)
			}
			if !sameUsage(r.Tokens, tt.want) || r.TokensEstimated != tt.wantEstimated {
				t.Errorf("reply tokens = %v estimated %v, want %v %v", r.Tokens, r.TokensEstimated, tt.want, tt.wantEstimated)
			}
			lines := readLines(t, dir)
			if got := loggedUsage(lines[1]); !sameUsage(got, tt.want) {
				t.Errorf("result line tokens = %v, want %v", lines[1]["tokens"], tt.want)
			}
			if est, _ := lines[1]["estimated"].(bool); est != tt.wantEstimated {
				t.Errorf("result line estimated = %v, want %v", lines[1]["estimated"], tt.wantEstimated)
			}
			want := int64(tt.want.InputTokens + tt.want.OutputTokens)
			if tokens, _, _ := b.counters(c.Endpoint()); tokens != want {
				t.Errorf("budget charged %d, want %d", tokens, want)
			}
		})
	}
}

// Acceptance (#561): every bill of the recorded claude-code sample is a
// plausible count for its call, input and output side, so the floors never
// throw an honest bill back to the bound; the pinned spares are the
// smallest margins above them.
func TestRecordedBillsArePlausible(t *testing.T) {
	rows := readBillSamples(t, filepath.Join("testdata", "command_usage", "claude-code.csv"))
	spare, outSpare := math.MaxInt, math.MaxInt
	for _, r := range rows {
		u := Usage{InputTokens: r[2], OutputTokens: r[3]}
		if !plausibleCommandUsage(u, r[0]) {
			t.Fatalf("recorded bill %+v for %d bytes sent is refused", u, r[0])
		}
		// The parser's output floor (models.envelopeUsage): the reply text,
		// which was all of stdout in text mode, at the ratio.
		if r[3] < EstimateTokens(r[1]) {
			t.Fatalf("recorded output %d for %d bytes of reply is below the output floor", r[3], r[1])
		}
		spare = min(spare, r[2]-EstimateTokens(r[0]))
		outSpare = min(outSpare, r[3]-EstimateTokens(r[1]))
	}
	if spare != 5397 || outSpare != 11 {
		t.Errorf("smallest margins above the floors: input %d, output %d; want 5397 and 11 (ADR 0014 #561 amendment)", spare, outSpare)
	}
}
