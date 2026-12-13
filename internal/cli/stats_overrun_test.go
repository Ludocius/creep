package cli

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
)

// Acceptance (#546): the gateway counts a reply's usage in full, so the
// calls that fill a run can spend past budget.max_tokens; --stats says by
// how much, and prints nothing when the run stayed within the limit.
func TestStatsReportsMaxTokensOverrun(t *testing.T) {
	tests := []struct {
		name      string
		maxTokens int
		in, out   int
		want      string // "" means no overrun line
	}{
		{"no limit known", 0, 900, 900, ""},
		{"under the limit", 1000, 500, 499, ""},
		{"at the limit", 1000, 500, 500, ""},
		{"just over the limit", 1000, 500, 501, "budget.max_tokens (1000) passed by 1 tokens"},
		{"command reply past its cap", 150_000, 83_155, 83_155, "budget.max_tokens (150000) passed by 16310 tokens"},
		// Sums past a 32-bit int must not wrap into "within the limit".
		{"huge usage", math.MaxInt32, math.MaxInt32, math.MaxInt32, "passed by 2147483647 tokens"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := newRunStats(nil)
			st.maxTokens = tt.maxTokens
			st.usage = gateway.Usage{InputTokens: tt.in, OutputTokens: tt.out}
			var b bytes.Buffer
			st.print(&b, pricing{})
			got := b.String()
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
