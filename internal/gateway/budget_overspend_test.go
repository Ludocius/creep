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
// call reserved is counted in full (each call capped at the run limit, so
// the counters cannot overflow). After a first call counted 400, counted
// spend can pass budget.max_tokens by the second call's excess, and then
// no later call is admitted.
func TestSendCountsOverspendInFull(t *testing.T) {
	tests := []struct {
		name         string
		reported     int
		wantCounted  int64
		wantAdmitted bool // a next call reserving 100 tokens
	}{
		{"under the limit leaves room", 499, 899, true},
		{"just over the room left", 501, 901, false},
		{"at the limit", 600, 1000, false},
		{"just over the limit", 601, 1001, false},
		{"far over the limit", 5000, 1400, false}, // one call counts at most the run limit
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newModelServer(t, `{}`)
			dir := runDir(t)
			b := newBudget(t, BudgetOptions{MaxTokens: 1000, MaxCalls: 9})
			l := openBudgetLog(t, dir, b)
			call := testCall(m.url("/v1"))
			for _, n := range []int{400, tt.reported} {
				call.Usage = usageOf(n)
				if _, err := l.Send(context.Background(), m.client(t), call); err != nil {
					t.Fatal(err)
				}
			}
			key := "http://127.0.0.1:" + m.port
			if tokens, _, endpoint := b.counters(key); tokens != tt.wantCounted || endpoint != tt.wantCounted {
				t.Fatalf("counted run %d, endpoint %d; want %d", tokens, endpoint, tt.wantCounted)
			}
			if got := loggedUsage(readLines(t, dir)[3]); got == nil || got.InputTokens != tt.reported {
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

// Acceptance (#546, #488): a command model's output past its reply cap is
// charged past the reservation and counted in full. A command call is
// charged a token per byte each way plus CommandOverheadTokens (O), and
// reserves O past its call's reservation. After a first call counted
// 1,800+O, counted spend can pass budget.max_tokens; a next call reserving
// 1+O is admitted only while it fits, and once counted spend reaches the
// limit nothing of a refused call is logged.
func TestExecCountsOverspendInFull(t *testing.T) {
	const limit, o = 40_000, CommandOverheadTokens
	const first = 1800 + o // 900 bytes echoed
	tests := []struct {
		name         string
		payloadBytes int // echoed back: the charge counts it twice
		wantCounted  int64
		wantAdmitted bool // a next call reserving 1 token, plus O
	}{
		{"next call just fits", 667, first + 1334 + o, true},    // 27,710: 12,289 left
		{"next call just misses", 668, first + 1336 + o, false}, // 27,712
		{"at the limit", 6812, limit, false},                    // 13,624 + O
		{"just over the limit", 6814, limit + 4, false},         // counted in full
		{"far over the limit", 30_000, first + limit, false},    // 72,288, capped at the run limit
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := runDir(t)
			b := newBudget(t, BudgetOptions{MaxTokens: limit, MaxCalls: 9})
			l := openBudgetLog(t, dir, b)
			c := fakeCommand(t, "echo", 10*time.Second)
			if _, err := l.Exec(context.Background(), c, commandCall(c, strings.Repeat("a", 900))); err != nil {
				t.Fatal(err)
			}
			r, err := l.Exec(context.Background(), c, commandCall(c, strings.Repeat("a", tt.payloadBytes)))
			if err != nil {
				t.Fatal(err)
			}
			if tokens, _, endpoint := b.counters(c.Endpoint()); tokens != tt.wantCounted || endpoint != tt.wantCounted {
				t.Fatalf("counted run %d, endpoint %d; want %d", tokens, endpoint, tt.wantCounted)
			}
			full := 2*tt.payloadBytes + o
			if r.Tokens == nil || r.Tokens.InputTokens+r.Tokens.OutputTokens != full {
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
			if n := len(readLines(t, dir)); n != 4 {
				t.Fatalf("egress.log has %d lines, want 4: the refused call logs nothing", n)
			}
		})
	}
}

// Regression (#546, PR #550 tester T1): a call settled past its reservation
// stays counted when another call in flight then settles under its own, so
// room the overspend used is never reopened for a later call.
func TestUnderSettleAfterOverspendReopensNoRoom(t *testing.T) {
	b := newBudget(t, BudgetOptions{MaxTokens: 1000, MaxCalls: 9})
	for range 2 { // A and B both in flight
		if err := b.reserve(testOrigin, 500); err != nil {
			t.Fatal(err)
		}
	}
	b.settle(testOrigin, 500, &Usage{InputTokens: 900}) // A: 400 past its reservation
	b.settle(testOrigin, 500, &Usage{InputTokens: 100}) // B: 400 under its own
	if tokens, _, _ := b.counters(testOrigin); tokens != 1000 {
		t.Fatalf("counted %d, want the real spend 1000", tokens)
	}
	if err := b.reserve(testOrigin, 300); !errors.Is(err, ErrBudgetExhausted) {
		t.Fatalf("reserve after the run was spent = %v, want refused", err)
	}
}

// Acceptance (#546): concurrent calls that each report four times their
// reservation are counted in full however their settles interleave: the
// run ends at or past budget.max_tokens and refuses the next call, and the
// overrun is bounded by the calls admitted before it filled.
func TestConcurrentOverspendRefusesLaterCalls(t *testing.T) {
	const calls, limit, reserve, reported = 12, 1000, 100, 400
	m := newModelServer(t, `{}`)
	dir := runDir(t)
	b := newBudget(t, BudgetOptions{MaxTokens: limit, MaxCalls: 100, MaxConcurrency: calls})
	l := openBudgetLog(t, dir, b)
	client := m.client(t)
	call := testCall(m.url("/v1"))
	call.ReserveTokens, call.Usage = reserve, usageOf(reported)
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
	_, sent, _ := b.counters("")
	tokens, _, _ := b.counters("http://127.0.0.1:" + m.port)
	if tokens < limit || tokens != sent*reported || sent > limit/reserve {
		t.Fatalf("counted %d over %d sent calls; want at least %d, each counted %d, at most %d calls", tokens, sent, limit, reported, limit/reserve)
	}
	_, err := l.Send(context.Background(), client, testCall(m.url("/v1")))
	wantRunTokensRefusal(t, err)
}
