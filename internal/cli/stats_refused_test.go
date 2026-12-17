package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/gateway/gatewaytest"
	"github.com/Ludocius/creep/internal/models"
)

// Acceptance (#715): --stats counts as sent only the requests egress.log
// holds a request line for; a consent or budget refusal is counted failed
// and refused instead, and a transport error after the request line is
// sent and failed. Each case goes through the production gateway.
func TestStatsSentMatchesEgressLog(t *testing.T) {
	e := gatewaytest.New(t, func([]byte) []byte { return []byte("{}") })
	tests := []struct {
		name      string
		consent   []string // CI policy origins: the only consent
		maxTokens int
		allow     []string // egress.allow
		canary    bool     // sent outside the pipeline's requests, as the tool canary is
		wantSent  int
		wantFail  int
		wantRefus int
	}{
		{"consent refused", nil, 1000, []string{e.Host()}, false, 0, 1, 1},
		{"budget refused", []string{e.URL()}, 1, []string{e.Host()}, false, 0, 1, 1},
		{"transport error", []string{e.URL()}, 1000, []string{"127.0.0.1:1"}, false, 1, 1, 0},
		{"success", []string{e.URL()}, 1000, []string{e.Host()}, false, 1, 0, 0},
		{"canary consent refused", nil, 1000, []string{e.Host()}, true, 0, 0, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			send := statsTransport(t, dir, tt.consent, tt.maxTokens, tt.allow)
			st := newRunStats(nil)
			counted := st.countSent(send)
			if !tt.canary {
				counted = st.countRequests(counted)
			}
			call := gateway.Call{Endpoint: e.URL() + "/v1/chat/completions", Model: "test-model", Purpose: "reader", Payload: []byte("{}"), ReserveTokens: 10}
			_, _ = counted(context.Background(), call)
			logged := egressRequests(t, dir)
			if st.sent != logged || st.sent != tt.wantSent || st.failed != tt.wantFail || st.refused != tt.wantRefus {
				t.Fatalf("sent %d, failed %d, refused %d; egress.log holds %d requests; want sent %d, failed %d, refused %d",
					st.sent, st.failed, st.refused, logged, tt.wantSent, tt.wantFail, tt.wantRefus)
			}
			var out bytes.Buffer
			st.print(&out, pricing{})
			if refusedLine := strings.Contains(out.String(), "refused by the gateway before sending: "); refusedLine != (tt.wantRefus > 0) {
				t.Errorf("refused line printed %t, want %t:\n%s", refusedLine, tt.wantRefus > 0, out.String())
			}
		})
	}
}

// statsTransport is the production transport of an HTTP model (the
// gateway's consent, budget, egress.log and allowlisted client) in dir.
func statsTransport(t *testing.T, dir string, consent []string, maxTokens int, allow []string) models.SendFunc {
	t.Helper()
	c, err := gateway.NewConsent(gateway.ConsentOptions{CI: true, Policy: consent})
	if err != nil {
		t.Fatal(err)
	}
	b, err := gateway.NewBudget(gateway.BudgetOptions{MaxTokens: maxTokens, MaxCalls: 10})
	if err != nil {
		t.Fatal(err)
	}
	log, err := gateway.OpenEgressLog(dir, c, b)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = log.Close() })
	client, err := gateway.NewClient(gateway.Options{Allow: allow})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	return models.Through(log, client)
}

func egressRequests(t *testing.T, dir string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "egress.log"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return bytes.Count(data, []byte(`"type":"request"`))
}

// The issue's run (#715): a command-model scan with no consent stops at
// the tool canary with exit 2; --stats reports no request sent and the
// canary refused, as the empty egress.log shows, and the error names the
// canary once.
func TestScanStatsRefusedCanary(t *testing.T) {
	cfg, prompts := commandScan(t, "answer", "")
	policy := filepath.Join(t.TempDir(), "policy.yaml")
	if err := os.WriteFile(policy, []byte("consent: []\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(policyEnv, policy)
	deps := commandDeps()
	deps.connect = connectWithoutPrompt
	code, out, errOut := runScanWith(deps, "--config", cfg, "scan", "--stats")
	if code != exitcode.ConfigError {
		t.Fatalf("exit %d, want %d\n%s\n%s", code, exitcode.ConfigError, out, errOut)
	}
	for _, want := range []string{"creep scan: tool canary: gateway call: command://",
		// Shared by the local refusal and the CI one, which names the policy instead.
		"no consent to send code to this endpoint",
		"model requests: 0 (0 sent, 0 from cache, 0 failed;", "refused by the gateway before sending: 1"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr lacks %q:\n%s", want, errOut)
		}
	}
	if n := strings.Count(errOut, "tool canary"); n != 1 {
		t.Errorf("stderr names the tool canary %d times, want once:\n%s", n, errOut)
	}
	if sent := savedPrompts(t, prompts); len(sent) != 0 {
		t.Errorf("the CLI received %d prompts with no consent", len(sent))
	}
	logs, _ := filepath.Glob(filepath.Join(".creep", "runs", "*", "egress.log"))
	for _, l := range logs {
		if data, _ := os.ReadFile(l); bytes.Contains(data, []byte(`"type":"request"`)) {
			t.Errorf("%s holds a request:\n%s", l, data)
		}
	}
}
