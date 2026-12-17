package report

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// Acceptance (#483): the report says whether token counts were reported by
// the model or estimated from bytes (a command model), per endpoint.
func TestEstimatedTokensInReport(t *testing.T) {
	result := func(id, tokens string) string {
		return `{"v":1,"type":"result","id":"` + id + `","outcome":"response"` + tokens + `}`
	}
	tests := []struct {
		name          string
		results       []string
		wantEstimated int64
		wantCounts    string
	}{
		{"measured", []string{
			result("a", `,"tokens":{"input":10,"output":2}`),
			result("b", `,"tokens":{"input":5,"output":1},"estimated":false`),
		}, 0, "15 / 3"},
		{"all estimated", []string{
			result("a", `,"tokens":{"input":10,"output":2},"estimated":true`),
			result("b", `,"tokens":{"input":5,"output":1},"estimated":true`),
		}, 2, "15 / 3 (estimated from bytes for 2 of 2 requests)"},
		{"mixed, one failed", []string{
			result("a", `,"tokens":{"input":10,"output":2},"estimated":true`),
			result("b", ``),
		}, 1, "10 / 2 (estimated from bytes for 1 of 2 requests)"},
		// A failed call has no tokens; a stray flag on it marks nothing.
		{"flag without tokens", []string{result("a", `,"estimated":true`), result("b", ``)}, 0, "0 / 0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			log := req("a", "command://claude-1") + "\n" + req("b", "command://claude-1") + "\n" + strings.Join(tt.results, "\n")
			dh, err := SummarizeEgress(strings.NewReader(log))
			if err != nil {
				t.Fatal(err)
			}
			ep := dh.Endpoints[0]
			if ep.Estimated != tt.wantEstimated || ep.TokenCounts() != tt.wantCounts {
				t.Fatalf("estimated %d, counts %q; want %d, %q", ep.Estimated, ep.TokenCounts(), tt.wantEstimated, tt.wantCounts)
			}
			var md bytes.Buffer
			writeDataHandling(&md, dh, Discovery{})
			html := sectionText(htmlDataHandlingSection(dh, Discovery{}))
			for format, out := range map[string]string{"markdown": md.String(), "html": html} {
				if !strings.Contains(out, tt.wantCounts) {
					t.Errorf("%s does not show %q:\n%s", format, tt.wantCounts, out)
				}
				if noted := strings.Contains(out, "except where marked estimated"); noted != (tt.wantEstimated > 0) {
					t.Errorf("%s estimate note shown = %v, want %v", format, noted, tt.wantEstimated > 0)
				}
			}
		})
	}
}

// sectionText is every paragraph and cell of an HTML section, in order.
func sectionText(s htmlSection) string {
	var b strings.Builder
	for _, p := range append(s.Before, s.After...) {
		b.WriteString(p.Text + "\n")
	}
	if s.Table != nil {
		for _, row := range s.Table.Rows {
			for _, c := range row {
				b.WriteString(c.Text + "\n")
			}
		}
	}
	return b.String()
}

// A retyped flag fails the summary closed, as any retyped field does.
func TestEstimatedFlagRetypedFailsClosed(t *testing.T) {
	log := req("a", "e") + "\n" + `{"v":1,"type":"result","id":"a","outcome":"response","tokens":{"input":1,"output":1},"estimated":"yes"}`
	if _, err := SummarizeEgress(strings.NewReader(log)); !errors.Is(err, ErrEgressLog) {
		t.Fatalf("error = %v, want ErrEgressLog", err)
	}
}
