package cli

import (
	"bytes"
	"context"
	"math"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
)

// Acceptance (#546): the gateway counts a reply's usage in full, so the
// calls that fill a run can spend past budget.max_tokens; --stats says by
// how much, and prints nothing when the run stayed within the limit. The
// sum is exact on a 32-bit int (GOARCH=386), where an int total would wrap.
func TestStatsReportsMaxTokensOverrun(t *testing.T) {
	const half = math.MaxInt32/2 + 1 // two of them pass a 32-bit int
	tests := []struct {
		name      string
		maxTokens int
		replies   []gateway.Usage
		want      string // "" means no overrun line
	}{
		{"no limit known", 0, []gateway.Usage{{InputTokens: 900, OutputTokens: 900}}, ""},
		{"under the limit", 1000, []gateway.Usage{{InputTokens: 500, OutputTokens: 499}}, ""},
		{"at the limit", 1000, []gateway.Usage{{InputTokens: 500}, {OutputTokens: 500}}, ""},
		{"just over the limit", 1000, []gateway.Usage{{InputTokens: 500}, {OutputTokens: 501}}, "budget.max_tokens (1000) passed by 1 tokens"},
		{"command reply past its cap", 150_000, []gateway.Usage{{InputTokens: 83_155, OutputTokens: 83_155}}, "budget.max_tokens (150000) passed by 16310 tokens"},
		{"32-bit sum at the largest limit", math.MaxInt32, []gateway.Usage{{InputTokens: half}, {InputTokens: half}}, "passed by 1 tokens"},
		{"32-bit sum at a small limit", 1000, []gateway.Usage{{InputTokens: half}, {InputTokens: half}}, "passed by 2147482648 tokens"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := newRunStats(nil)
			st.maxTokens = tt.maxTokens
			for _, u := range tt.replies {
				reply := &gateway.Reply{Status: 200, Tokens: &u}
				send := st.countSent(func(context.Context, gateway.Call) (*gateway.Reply, error) { return reply, nil })
				if _, err := send(context.Background(), gateway.Call{Purpose: "reader"}); err != nil {
					t.Fatal(err)
				}
			}
			var b bytes.Buffer
			st.print(&b, pricing{})
			got := b.String()
			if strings.Contains(got, "tokens sent: -") {
				t.Fatalf("token total wrapped negative:\n%s", got)
			}
			if tt.want == "" {
				if strings.Contains(got, "passed by") {
					t.Fatalf("overrun line printed within the limit:\n%s", got)
				}
				return
			}
			if !strings.Contains(got, tt.want) {
				t.Fatalf("stats lack %q:\n%s", tt.want, got)
			}
		})
	}
}

// addTokens saturates instead of wrapping, so the printed totals stay
// non-negative on a 32-bit int.
func TestAddTokensSaturates(t *testing.T) {
	tests := []struct{ a, b, want int }{
		{1, 2, 3},
		{math.MaxInt - 1, 1, math.MaxInt},
		{math.MaxInt, 1, math.MaxInt},
		{math.MaxInt, math.MaxInt, math.MaxInt},
		{5, 0, 5},
	}
	for _, tt := range tests {
		if got := addTokens(tt.a, tt.b); got != tt.want {
			t.Errorf("addTokens(%d, %d) = %d, want %d", tt.a, tt.b, got, tt.want)
		}
	}
}
