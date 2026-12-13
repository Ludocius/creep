package gateway

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// wantRunTokensRefusal fails unless err is a run token BudgetError.
func wantRunTokensRefusal(t *testing.T, err error) {
	t.Helper()
	var be *BudgetError
	if !errors.As(err, &be) || be.Limit != LimitRunTokens {
		t.Fatalf("next call = %v, want a run token BudgetError", err)
	}
}

// Acceptance (#546): an HTTP provider that reports more tokens than the
// call reserved is counted only up to budget.max_tokens. The result line
// keeps the full report, and a run the report fills admits no later call.
func TestSendCountsOverspendUpToMaxTokens(t *testing.T) {
	tests := []struct {
		name         string
		reported     int
		wantCounted  int64
		wantAdmitted bool // a next call reserving 100 tokens
	}{
		{"under the limit leaves room", 899, 899, true},
		{"just over the room left", 901, 901, false},
		{"at the limit", 1000, 1000, false},
		{"just over the limit", 1001, 1000, false},
		{"far over the limit", 5000, 1000, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newModelServer(t, `{}`)
			dir := runDir(t)
			b := newBudget(t, BudgetOptions{MaxTokens: 1000, MaxCalls: 9})
			l := openBudgetLog(t, dir, b)
			call := testCall(m.url("/v1"))
			call.Usage = usageOf(tt.reported)
			if _, err := l.Send(context.Background(), m.client(t), call); err != nil {
				t.Fatal(err)
			}
			key := "http://127.0.0.1:" + m.port
			if tokens, _, endpoint := b.counters(key); tokens != tt.wantCounted || endpoint != tt.wantCounted {
				t.Fatalf("counted run %d, endpoint %d; want %d", tokens, endpoint, tt.wantCounted)
			}
			if got := loggedUsage(readLines(t, dir)[1]); got == nil || got.InputTokens != tt.reported {
				t.Fatalf("result line tokens = %v, want the full report %d", got, tt.reported)
			}
			_, err := l.Send(context.Background(), m.client(t), testCall(m.url("/v1")))
			if tt.wantAdmitted {
				if err != nil {
					t.Fatalf("next Send = %v, want admitted", err)
				}
				return
			}
			wantRunTokensRefusal(t, err)
		})
	}
}

// Acceptance (#546): a command model's output past its reply cap is
// estimated past the reservation; the run counts it only up to
// budget.max_tokens, and once full refuses even a one-token call.
func TestExecCountsOverspendUpToMaxTokens(t *testing.T) {
	tests := []struct {
		name         string
		payloadBytes int // echoed back: the estimate counts it twice
		wantCounted  int64
		wantAdmitted bool // a next call reserving 1 token
	}{
		{"just under the limit", 2241, 996, true},  // 498 in, 498 out
		{"at the limit", 2250, 1000, false},        // 500 in, 500 out
		{"just over the limit", 2259, 1000, false}, // 502 in, 502 out
		{"far over the limit", 9000, 1000, false},  // 2,000 in, 2,000 out
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := runDir(t)
			b := newBudget(t, BudgetOptions{MaxTokens: 1000, MaxCalls: 9})
			l := openBudgetLog(t, dir, b)
			c := fakeCommand(t, "echo", 10*time.Second)
			r, err := l.Exec(context.Background(), c, commandCall(c, strings.Repeat("a", tt.payloadBytes)))
			if err != nil {
				t.Fatal(err)
			}
			if tokens, _, endpoint := b.counters(c.Endpoint()); tokens != tt.wantCounted || endpoint != tt.wantCounted {
				t.Fatalf("counted run %d, endpoint %d; want %d", tokens, endpoint, tt.wantCounted)
			}
			full := int64(2 * EstimateTokens(tt.payloadBytes))
			if r.Tokens == nil || int64(r.Tokens.InputTokens+r.Tokens.OutputTokens) != full {
				t.Fatalf("reply tokens = %v, want the full estimate %d", r.Tokens, full)
			}
			next := commandCall(c, "a")
			next.ReserveTokens = 1
			_, err = l.Exec(context.Background(), c, next)
			if tt.wantAdmitted {
				if err != nil {
					t.Fatalf("next Exec = %v, want admitted", err)
				}
				return
			}
			wantRunTokensRefusal(t, err)
			if n := len(readLines(t, dir)); n != 2 {
				t.Fatalf("egress.log has %d lines, want 2: the refused call logs nothing", n)
			}
		})
	}
}

// Acceptance (#546): concurrent calls that each report four times their
// reservation never take the counted spend past budget.max_tokens, however
// their settles interleave, and the full run refuses the next call.
func TestConcurrentOverspendStaysInMaxTokens(t *testing.T) {
	const calls, limit = 12, 1000
	m := newModelServer(t, `{}`)
	dir := runDir(t)
	b := newBudget(t, BudgetOptions{MaxTokens: limit, MaxCalls: 100, MaxConcurrency: calls})
	l := openBudgetLog(t, dir, b)
	client := m.client(t)
	call := testCall(m.url("/v1"))
	call.Usage = usageOf(4 * call.ReserveTokens)
	var wg sync.WaitGroup
	for range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := l.Send(context.Background(), client, call)
			if err != nil && !errors.Is(err, ErrBudgetExhausted) {
				t.Errorf("Send = %v, want success or a budget refusal", err)
			}
		}()
	}
	wg.Wait()
	key := "http://127.0.0.1:" + m.port
	if tokens, _, endpoint := b.counters(key); tokens != limit || endpoint != limit {
		t.Fatalf("counted run %d, endpoint %d; want exactly the limit %d", tokens, endpoint, limit)
	}
	_, err := l.Send(context.Background(), client, testCall(m.url("/v1")))
	wantRunTokensRefusal(t, err)
}
