package gateway

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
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

// Acceptance (#483, #488): a successful command call is charged a token
// per byte sent and received plus CommandOverheadTokens, or what call.Usage
// reads from stdout, and the result line, the Reply and the budget all
// carry that number; every call reserves its reservation plus the overhead,
// logged on the request line, and a failed run keeps that spent.
func TestExecChargesCommandTokens(t *testing.T) {
	const o = CommandOverheadTokens
	payload := strings.Repeat("a", 90) // echoed back: 90 bytes each way
	reported := func([]byte) (Usage, bool) { return Usage{InputTokens: 9000, OutputTokens: 30}, true }
	tests := []struct {
		name          string
		mode          string
		usage         func([]byte) (Usage, bool)
		wantErr       error
		wantTokens    *Usage
		wantEstimated bool
		wantCharged   int64
	}{
		{"estimated from bytes", "echo", nil, nil, &Usage{InputTokens: 90 + o, OutputTokens: 90}, true, 180 + o},
		{"no count on stdout", "echo", func([]byte) (Usage, bool) { return Usage{}, false }, nil, &Usage{InputTokens: 90 + o, OutputTokens: 90}, true, 180 + o},
		{"reported by the CLI", "echo", reported, nil, &Usage{InputTokens: 9000, OutputTokens: 30}, false, 9030},
		{"tool use keeps the reservation", "touch", nil, ErrToolUse, nil, false, 100 + o},
		{"failure keeps the reservation", "exit3", reported, ErrCommandFailed, nil, false, 100 + o},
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
			if got, _ := lines[0]["reserve"].(float64); got != 100+o {
				t.Errorf("request line reserve = %v, want %d", lines[0]["reserve"], 100+o)
			}
			if got := loggedUsage(lines[1]); !sameUsage(got, tt.wantTokens) {
				t.Errorf("result line tokens = %v, want %v", lines[1]["tokens"], tt.wantTokens)
			}
			if est, _ := lines[1]["estimated"].(bool); est != tt.wantEstimated {
				t.Errorf("result line estimated = %v, want %v", lines[1]["estimated"], tt.wantEstimated)
			}
			checkRawResultLine(t, dir, tt.wantTokens != nil, tt.wantEstimated)
			if tokens, _, endpoint := b.counters(c.Endpoint()); tokens != tt.wantCharged || endpoint != tt.wantCharged {
				t.Errorf("budget charged %d (endpoint %d), want %d", tokens, endpoint, tt.wantCharged)
			}
		})
	}
}

// Acceptance (#483, #488): budget.max_tokens applies to the charge. A
// reply whose charge exceeds what is left exhausts the run, and the next
// call is refused before anything is written or run; a resumed log
// charges the same tokens again.
func TestExecEnforcesMaxTokensOnEstimate(t *testing.T) {
	const o = CommandOverheadTokens
	dir := runDir(t)
	b := newBudget(t, BudgetOptions{MaxTokens: 40_000, MaxCalls: 10})
	l := openBudgetLog(t, dir, b)
	c := fakeCommand(t, "echo", 10*time.Second)
	small := commandCall(c, strings.Repeat("a", 900))
	if _, err := l.Exec(context.Background(), c, small); err != nil {
		t.Fatal(err)
	}
	if tokens, _, _ := b.counters(c.Endpoint()); tokens != 1800+o {
		t.Fatalf("charged %d after the first call, want %d", tokens, 1800+o)
	}
	big := commandCall(c, strings.Repeat("a", 9000)) // admitted on its 100+O reservation
	if _, err := l.Exec(context.Background(), c, big); err != nil {
		t.Fatal(err)
	}
	const spent = 1800 + o + 18_000 + o // past the limit, counted in full (#546)
	if tokens, _, _ := b.counters(c.Endpoint()); tokens != spent {
		t.Fatalf("charged %d, want %d", tokens, spent)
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
	resumed := newBudget(t, BudgetOptions{MaxTokens: 100_000, MaxCalls: 10})
	openBudgetLog(t, dir, resumed)
	if tokens, calls, _ := resumed.counters(""); tokens != spent || calls != 2 {
		t.Fatalf("resumed budget: %d tokens, %d calls; want the logged %d and 2 calls", tokens, calls, spent)
	}
}

// Acceptance (#488): a resumed log charges each command call what the
// first run charged it: the logged bound for a finished call, the logged
// reservation with its overhead for a failed one, and for a call cut
// before its result line (only the request line on disk) that same
// reservation, so a crash never makes the CLI's overhead free.
func TestResumedLogChargesCommandOverhead(t *testing.T) {
	const o = CommandOverheadTokens
	tests := []struct {
		name string
		mode string
		cut  bool // drop the result line, as a crash mid-call leaves it
		want int64
	}{
		{"finished call", "echo", false, 180 + o},
		{"failed call", "exit3", false, 100 + o},
		{"cut mid-call", "echo", true, 100 + o},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := runDir(t)
			l := openBudgetLog(t, dir, roomyBudget(t))
			c := fakeCommand(t, tt.mode, 10*time.Second)
			_, _ = l.Exec(context.Background(), c, commandCall(c, strings.Repeat("a", 90)))
			_ = l.Close()
			if tt.cut {
				keepFirstLine(t, filepath.Join(dir, egressLogName))
			}
			resumed := newBudget(t, BudgetOptions{MaxTokens: 100_000, MaxCalls: 10})
			openBudgetLog(t, dir, resumed)
			if tokens, calls, _ := resumed.counters(""); tokens != tt.want || calls != 1 {
				t.Fatalf("resumed budget: %d tokens, %d calls; want %d and 1", tokens, calls, tt.want)
			}
		})
	}
}

// keepFirstLine truncates a log to its first line, the request line.
func keepFirstLine(t *testing.T, path string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	i := strings.IndexByte(string(b), '\n')
	if i < 0 {
		t.Fatalf("log has no complete line: %q", b)
	}
	if err := os.Truncate(path, int64(i+1)); err != nil {
		t.Fatal(err)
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

// checkRawResultLine ties the live preset check (.github/scripts/
// presets-live.sh check_usage, #643) to the bytes the gateway writes: it
// searches the raw result line for `"outcome":"response","tokens":{` and
// `"estimated":true`, so a reordered or renamed field must fail here too.
func checkRawResultLine(t *testing.T, dir string, tokens, estimated bool) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, egressLogName)) //nolint:gosec // G304: the test's own run directory
	if err != nil {
		t.Fatal(err)
	}
	var result string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.Contains(line, `"type":"result"`) {
			result = line
		}
	}
	if got := strings.Contains(result, `"outcome":"response","tokens":{`); got != tokens {
		t.Errorf("raw result line %q: response with tokens %v, want %v", result, got, tokens)
	}
	if got := strings.Contains(result, `"estimated":true`); got != estimated {
		t.Errorf("raw result line %q: estimated %v, want %v", result, got, estimated)
	}
}
