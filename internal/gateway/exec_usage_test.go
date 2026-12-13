package gateway

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		bytes, want int
	}{
		{-1, 0},
		{0, 0},
		{1, 1},   // any byte costs a token
		{45, 10}, // exactly 4.5 bytes per token
		{46, 11}, // rounds up
		{450_000, 100_000},
		{math.MaxInt32, 477_218_589}, // no overflow on a 32-bit int
	}
	for _, tt := range tests {
		if got := EstimateTokens(tt.bytes); got != tt.want {
			t.Errorf("EstimateTokens(%d) = %d, want %d", tt.bytes, got, tt.want)
		}
	}
}

// Acceptance (#483): a command model's tokens are estimated from the bytes
// sent and received, or read from stdout when call.Usage can, and the
// result line, the Reply and the budget all carry that number; a failed
// run keeps its reservation spent and logs no tokens.
func TestExecChargesCommandTokens(t *testing.T) {
	payload := strings.Repeat("a", 90) // 20 tokens each way through echo
	reported := func([]byte) (Usage, bool) { return Usage{InputTokens: 7, OutputTokens: 3}, true }
	tests := []struct {
		name          string
		mode          string
		usage         func([]byte) (Usage, bool)
		wantErr       error
		wantTokens    *Usage
		wantEstimated bool
		wantCharged   int64
	}{
		{"estimated from bytes", "echo", nil, nil, &Usage{InputTokens: 20, OutputTokens: 20}, true, 40},
		{"no count on stdout", "echo", func([]byte) (Usage, bool) { return Usage{}, false }, nil, &Usage{InputTokens: 20, OutputTokens: 20}, true, 40},
		{"reported by the CLI", "echo", reported, nil, &Usage{InputTokens: 7, OutputTokens: 3}, false, 10},
		{"tool use keeps the reservation", "touch", nil, ErrToolUse, nil, false, 100},
		{"failure keeps the reservation", "exit3", reported, ErrCommandFailed, nil, false, 100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := runDir(t)
			b := roomyBudget(t)
			l := openBudgetLog(t, dir, b)
			c := fakeCommand(t, tt.mode, 10*time.Second)
			call := commandCall(c, payload)
			call.Usage = tt.usage
			r, err := l.Exec(context.Background(), c, call)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("Exec error = %v, want %v", err, tt.wantErr)
			}
			if r != nil && (!sameUsage(r.Tokens, tt.wantTokens) || r.TokensEstimated != tt.wantEstimated) {
				t.Errorf("reply tokens = %v estimated %v, want %v %v", r.Tokens, r.TokensEstimated, tt.wantTokens, tt.wantEstimated)
			}
			lines := readLines(t, dir)
			if len(lines) != 2 {
				t.Fatalf("lines = %v", lines)
			}
			if got := loggedUsage(lines[1]); !sameUsage(got, tt.wantTokens) {
				t.Errorf("result line tokens = %v, want %v", lines[1]["tokens"], tt.wantTokens)
			}
			if est, _ := lines[1]["estimated"].(bool); est != tt.wantEstimated {
				t.Errorf("result line estimated = %v, want %v", lines[1]["estimated"], tt.wantEstimated)
			}
			if tokens, _, endpoint := b.counters(c.Endpoint()); tokens != tt.wantCharged || endpoint != tt.wantCharged {
				t.Errorf("budget charged %d (endpoint %d), want %d", tokens, endpoint, tt.wantCharged)
			}
		})
	}
}

// Acceptance (#483, #546): budget.max_tokens applies to the estimate. A
// reply whose estimate exceeds what is left is counted up to the limit and
// exhausts the run, and the next call is refused before anything is written
// or run; a resumed log charges the logged estimates again, up to its limit.
func TestExecEnforcesMaxTokensOnEstimate(t *testing.T) {
	dir := runDir(t)
	b := newBudget(t, BudgetOptions{MaxTokens: 1000, MaxCalls: 10})
	l := openBudgetLog(t, dir, b)
	c := fakeCommand(t, "echo", 10*time.Second)
	small := commandCall(c, strings.Repeat("a", 900)) // 200 in, 200 out
	if _, err := l.Exec(context.Background(), c, small); err != nil {
		t.Fatal(err)
	}
	if tokens, _, _ := b.counters(c.Endpoint()); tokens != 400 {
		t.Fatalf("charged %d after the first call, want the estimate 400", tokens)
	}
	big := commandCall(c, strings.Repeat("a", 2700)) // 600 in, 600 out: 1,200, past the 600 left
	if _, err := l.Exec(context.Background(), c, big); err != nil {
		t.Fatal(err)
	}
	if tokens, _, _ := b.counters(c.Endpoint()); tokens != 1000 {
		t.Fatalf("charged %d, want the run limit: 400 plus the 600 left", tokens)
	}
	_, err := l.Exec(context.Background(), c, small)
	var be *BudgetError
	if !errors.As(err, &be) || be.Limit != LimitRunTokens {
		t.Fatalf("third Exec = %v, want a run token BudgetError", err)
	}
	if n := len(readLines(t, dir)); n != 4 {
		t.Fatalf("egress.log has %d lines, want 4: the refused call logs nothing", n)
	}
	_ = l.Close()
	resumed := newBudget(t, BudgetOptions{MaxTokens: 5000, MaxCalls: 10})
	openBudgetLog(t, dir, resumed)
	if tokens, calls, _ := resumed.counters(""); tokens != 400+1200 || calls != 2 {
		t.Fatalf("resumed budget: %d tokens, %d calls; want the logged estimates 1600 and 2 calls", tokens, calls)
	}
}

func sameUsage(a, b *Usage) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func loggedUsage(line map[string]any) *Usage {
	m, ok := line["tokens"].(map[string]any)
	if !ok {
		return nil
	}
	in, _ := m["input"].(float64)
	out, _ := m["output"].(float64)
	return &Usage{InputTokens: int(in), OutputTokens: int(out)}
}
