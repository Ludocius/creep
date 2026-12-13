package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
// at the budget (exit 4). An installed recipe adds its two fixture checks
// and its hint to every step (PR #558 tester T1); --stability multiplies
// the steps but not the checks.
func TestCommandEstimateAdviceCompletesTheScan(t *testing.T) {
	// stopped is the exit of the scan on 30,000 tokens: 4 when the budget
	// runs out mid-scan, 3 when it runs out during the recipe fixture
	// checks, before discovery, which fails the check.
	tests := []struct {
		name    string
		recipe  bool
		flags   []string
		stopped int
	}{
		{"no recipe", false, nil, exitcode.Incomplete},
		{"no recipe, three samples", false, []string{"--stability", "3"}, exitcode.Incomplete},
		{"recipe", true, nil, exitcode.ModelOrSandbox},
		{"recipe, three samples", true, []string{"--stability", "3"}, exitcode.ModelOrSandbox},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mode := "answer"
			if tt.recipe {
				mode = "recipe" // answers the template's sql_injection@9 fixture vulnerable
			}
			cfg, _ := commandScan(t, mode, "")
			if tt.recipe {
				installTemplate(t)
			}
			adviceCompletesCommandScan(t, cfg, tt.flags, tt.stopped)
		})
	}
}

// adviceCompletesCommandScan checks that a scan on 30,000 tokens exits
// stopped and the scan on estimate's advised budget.max_tokens ends.
func adviceCompletesCommandScan(t *testing.T, cfg string, flags []string, stopped int) {
	t.Helper()
	scan := append(append([]string{"--config", cfg}, flags...), "scan")
	appendConfig(t, cfg, "budget:\n  max_tokens: 30000\n")
	if code, out, errOut := runScanWith(commandDeps(), scan...); code != stopped {
		t.Fatalf("scan on 30,000 tokens: exit %d, want %d\n%s\n%s", code, stopped, out, errOut)
	}
	code, estimate, errOut := runScanWith(commandDeps(), append(append([]string{"--config", cfg}, flags...), "estimate")...)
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
	if code, out, errOut := runScanWith(commandDeps(), scan...); code != exitcode.OK && code != exitcode.GateExceeded {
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

var tierMCalls = regexp.MustCompile(`(?m)^M(?: \*)?\s+(\d+)\s`)

// Regression (PR #558 tester T1): estimate counts an installed recipe's two
// fixture checks for an HTTP model as well, so its advice covers them.
func TestEstimateCountsRecipeChecks(t *testing.T) {
	calls := func(out string) int {
		m := tierMCalls.FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("no tier M row:\n%s", out)
		}
		n, _ := strconv.Atoi(m[1])
		return n
	}
	cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
	before := calls(estimateOK(t, cfg))
	installTemplate(t)
	if after := calls(estimateOK(t, cfg)); after != before+2 {
		t.Fatalf("tier M counts %d calls with a recipe, %d without; want 2 more", after, before)
	}
}
