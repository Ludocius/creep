package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
)

// Acceptance (#488): estimate prices a command model's calls as the gateway
// charges them (a token per byte, the reply cap and CommandOverheadTokens
// per call, the tool canary included), so its advice lets the scan through
// the gateway finish. The same scan on the budget estimate refused stops
// at the budget (exit 4).
func TestCommandEstimateAdviceCompletesTheScan(t *testing.T) {
	cfg, _ := commandScan(t, "answer", "")
	appendConfig(t, cfg, "budget:\n  max_tokens: 30000\n")
	if code, out, errOut := runScanWith(commandDeps(), "--config", cfg, "scan"); code != exitcode.Incomplete {
		t.Fatalf("scan on 30,000 tokens: exit %d, want %d (budget)\n%s\n%s", code, exitcode.Incomplete, out, errOut)
	}
	code, estimate, errOut := runScanWith(commandDeps(), "estimate", "--config", cfg)
	if code != exitcode.OK || !strings.Contains(estimate, "to finish, set at least") {
		t.Fatalf("estimate exit %d gives no advice:\n%s\n%s", code, estimate, errOut)
	}
	if !strings.Contains(estimate, fmt.Sprintf("plus %d tokens per call, the tool canary included", gateway.CommandOverheadTokens)) {
		t.Errorf("estimate does not state the command charge:\n%s", estimate)
	}
	need := 0
	for _, m := range adviceValue.FindAllStringSubmatch(estimate, -1) {
		if m[1] != "budget.max_tokens" {
			continue
		}
		n, err := strconv.Atoi(m[2])
		if err != nil {
			t.Fatal(err)
		}
		need = max(need, n)
	}
	if need == 0 {
		t.Fatalf("estimate advises no budget.max_tokens:\n%s", estimate)
	}
	appendConfig(t, cfg, fmt.Sprintf("budget:\n  max_tokens: %d\n", need))
	if code, out, errOut := runScanWith(commandDeps(), "--config", cfg, "scan"); code != exitcode.OK && code != exitcode.GateExceeded {
		logs, _ := filepath.Glob(filepath.Join(".creep", "runs", "*", "egress.log"))
		var spent []string
		for _, l := range logs {
			data, _ := os.ReadFile(l) //nolint:gosec // G304: the test's own run directory
			spent = append(spent, string(data))
		}
		t.Fatalf("scan on the advised %d tokens: exit %d, want a complete run\n%s\n%s\nestimate:\n%s\negress:\n%s", need, code, out, errOut, estimate, strings.Join(spent, "\n"))
	}
}

// appendConfig replaces the budget block of the test's own config file.
func appendConfig(t *testing.T, cfg, budget string) {
	t.Helper()
	base, err := os.ReadFile(cfg)
	if err != nil {
		t.Fatal(err)
	}
	kept := strings.Split(string(base), "budget:\n")[0]
	// G703: cfg is the test's own file inside t.TempDir().
	if err := os.WriteFile(cfg, []byte(kept+budget), 0o600); err != nil { //nolint:gosec
		t.Fatal(err)
	}
}
