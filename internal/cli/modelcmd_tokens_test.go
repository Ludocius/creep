package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
)

var commandTokensLine = regexp.MustCompile(`tokens sent: (\d+) in, (\d+) out \((\d+) replies estimated from bytes`)

// Acceptance (#483, field test with the claude-code preset): a scan through
// a command model no longer reports "0 in, 0 out". --stats, egress.log and
// the Markdown report carry the gateway's estimate and say it is one.
func TestScanThroughCommandModelEstimatesTokens(t *testing.T) {
	cfg, _ := commandScan(t, "answer", "")
	code, stdout, stderr := runScanWith(commandDeps(), "--config", cfg, "scan", "--stats")
	if code != exitcode.OK && code != exitcode.GateExceeded {
		t.Fatalf("exit %d; stderr %s", code, stderr)
	}
	m := commandTokensLine.FindStringSubmatch(stdout + stderr)
	if m == nil || m[1] == "0" || m[2] == "0" || m[3] == "0" {
		t.Fatalf("stats do not show estimated command tokens:\n%s\n%s", stdout, stderr)
	}
	if strings.Contains(stdout+stderr, "reported no count") {
		t.Errorf("a command reply counted as reporting nothing:\n%s", stdout+stderr)
	}
	logs, _ := filepath.Glob(filepath.Join(".creep", "runs", "*", "egress.log"))
	if len(logs) != 1 {
		t.Fatalf("egress logs = %v", logs)
	}
	data, err := os.ReadFile(logs[0])
	if err != nil {
		t.Fatal(err)
	}
	results, estimated := strings.Count(string(data), `"type":"result"`), strings.Count(string(data), `"estimated":true`)
	if results == 0 || estimated != results {
		t.Errorf("egress.log marks %d of %d results estimated, want all:\n%s", estimated, results, data)
	}
	md, err := os.ReadFile(filepath.Join(".creep", "report.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(md), "estimated from bytes for") || !strings.Contains(string(md), "except where marked estimated") {
		t.Errorf("report.md does not say the tokens are estimated:\n%s", md)
	}
	// The report's prose states the charge; it must be the gateway's (#500
	// A1, #488).
	charge := fmt.Sprintf("one token per byte sent and received plus %d tokens per call", gateway.CommandOverheadTokens)
	if !strings.Contains(string(md), charge) {
		t.Errorf("report.md does not state the gateway charge %q:\n%s", charge, md)
	}
}

// The stats line names estimated replies apart from replies with no count,
// and a reply from the run-state cache (no gateway count) still falls back
// to the count the reply itself reports.
func TestRunStatsEstimatedTokens(t *testing.T) {
	reported := func([]byte) (gateway.Usage, bool) { return gateway.Usage{InputTokens: 10, OutputTokens: 2}, true }
	estimate := gateway.Reply{Status: 200, Tokens: &gateway.Usage{InputTokens: 7, OutputTokens: 3}, TokensEstimated: true}
	priced := pricing{in: 3, out: 15}
	tests := []struct {
		name             string
		reply            gateway.Reply
		usage            func([]byte) (gateway.Usage, bool)
		price            pricing
		wantIn           int
		wantEstimated    int
		wantNoUsage      int
		wantCostEstimate bool
	}{
		{"command estimate", estimate, nil, pricing{}, 7, 1, 0, false},
		// A cost computed from estimated tokens says so (#483 A3).
		{"command estimate, priced", estimate, nil, priced, 7, 1, 0, true},
		// No number is computed for subscription quota, so nothing to mark.
		{"command estimate, quota", estimate, nil, pricing{in: 3, out: 15, quota: true}, 7, 1, 0, false},
		{"gateway count wins", gateway.Reply{Status: 200, Tokens: &gateway.Usage{InputTokens: 4, OutputTokens: 1}}, reported, priced, 4, 0, 0, false},
		{"reply's own count", gateway.Reply{Status: 200}, reported, priced, 10, 0, 0, false},
		{"no count at all", gateway.Reply{Status: 200}, nil, priced, 0, 0, 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := newRunStats(nil)
			send := st.countRequests(st.countSent(func(context.Context, gateway.Call) (*gateway.Reply, error) { r := tt.reply; return &r, nil }))
			_, _ = send(context.Background(), gateway.Call{Purpose: "reader", Usage: tt.usage})
			if st.usage.InputTokens != tt.wantIn || st.estimated != tt.wantEstimated || st.noUsage != tt.wantNoUsage {
				t.Fatalf("tokens in %d, estimated %d, no usage %d", st.usage.InputTokens, st.estimated, st.noUsage)
			}
			var out strings.Builder
			st.print(&out, tt.price)
			if got := strings.Contains(out.String(), "estimated from bytes"); got != (tt.wantEstimated > 0) {
				t.Errorf("estimate named = %v:\n%s", got, out.String())
			}
			costLine := out.String()[strings.Index(out.String(), "  cost: "):]
			if got := strings.Contains(costLine, "(estimated)"); got != tt.wantCostEstimate {
				t.Errorf("cost marked estimated = %v, want %v:\n%s", got, tt.wantCostEstimate, costLine)
			}
		})
	}
}
