package gateway

import (
	"context"
	"strings"
	"testing"
)

// Acceptance (#544): Left is what the planner plans against: the limits
// less what the run counted, a reopened log's spend included, never below
// zero, and reading it changes nothing.
func TestBudgetLeft(t *testing.T) {
	tests := []struct {
		name       string
		log        string // a reopened run's egress.log
		usages     []int  // reported input tokens of each call sent
		wantTokens int
		wantCalls  int
	}{
		{"fresh run", "", nil, 1000, 9},
		{"settled calls", "", []int{100, 250}, 650, 7},
		{"overspend clamps at zero", "", []int{400, 900}, 0, 7},
		{"resumed run starts from its log", cutLine + settledLine, nil, 988, 8},
		{"resumed run then spends", cutLine, []int{300}, 600, 7},
		{"calls exhausted by the log", strings.Repeat(`{"type":"request","id":"x","reserve":1}`+"\n", 12), nil, 988, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newModelServer(t, `{}`)
			dir := runDir(t)
			writeLog(t, dir, tt.log)
			b := newBudget(t, BudgetOptions{MaxTokens: 1000, MaxCalls: 9})
			l := openBudgetLog(t, dir, b)
			for _, n := range tt.usages {
				call := testCall(m.url("/v1"))
				call.Usage = usageOf(n)
				if _, err := l.Send(context.Background(), m.client(t), call); err != nil {
					t.Fatal(err)
				}
			}
			before, calls := b.tokens, b.calls
			for range 2 {
				if tokens, calls := l.BudgetLeft(); tokens != tt.wantTokens || calls != tt.wantCalls {
					t.Fatalf("left %d tokens, %d calls; want %d, %d", tokens, calls, tt.wantTokens, tt.wantCalls)
				}
			}
			if b.tokens != before || b.calls != calls {
				t.Fatal("Left changed the counters")
			}
		})
	}
}

// A log with no budget refuses every call, so nothing is left to plan.
func TestBudgetLeftWithoutBudget(t *testing.T) {
	l, err := OpenEgressLog(runDir(t), allowAllConsent(t), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	if tokens, calls := l.BudgetLeft(); tokens != 0 || calls != 0 {
		t.Fatalf("left %d tokens, %d calls; want none", tokens, calls)
	}
}
