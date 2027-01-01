package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/state"
)

// Protection (#832 review T1): a model CLI that reports its own failure
// with exit 0 is tried as often as one that exits non-zero, each try in
// egress.log, and is never cached: the same scan with a healthy CLI sends
// that call again and finishes.
func TestErrorEnvelopeIsNotCached(t *testing.T) {
	cfg := presetDoctor(t, "claude", "claude-code", "iserror")
	deps := commandDeps()
	deps.retryWait = noWait
	code, out, errOut := runScanWith(deps, "scan", "--config", cfg)
	if code != exitcode.Incomplete || strings.Count(errOut, "the reader stopped: the model command reported an error in its reply; creep never shows") != 1 {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	log, err := os.ReadFile(filepath.Join(stateDir, "runs", onlyRun(t), "egress.log"))
	if err != nil {
		t.Fatal(err)
	}
	if got := bytes.Count(log, []byte(`"purpose":"reader"`)); got != 3 {
		t.Errorf("egress.log holds %d reader requests, want 3:\n%s", got, log)
	}
	if strings.Contains(out+errOut+string(log), "ZZQUOTA") {
		t.Errorf("the CLI's output was shown:\n%s\n%s", out, errOut)
	}
	// A kept one would fail a replay, or a resumed run, as the live call did.
	if _, _, errOut = runScanWith(deps, "scan", "--replay", "--config", cfg); strings.Contains(errOut, " stopped: ") {
		t.Errorf("the error envelope was recorded:\n%s", errOut)
	}
	t.Setenv(fakeCLIEnv, "answer")
	if code, out, errOut = runScanWith(deps, "scan", "--config", cfg); code != exitcode.OK || strings.Contains(errOut, " stopped: ") {
		t.Errorf("healthy scan: exit %d\n%s\n%s", code, out, errOut)
	}
}

// An unreadable reply an older creep cached is asked again and replaced by
// a live scan; a replay, which never calls, still fails on it.
func TestCachedUnreadableReply(t *testing.T) {
	cfg := scanRepo(t, map[string]string{"app.py": leakyApp}, "")
	var key state.Key
	first := &flakyModel{}
	deps := flakyDeps(first)
	deps.connect = func(*config.Resolved, string, io.Writer) (modelLink, error) {
		return modelLink{close: func() error { return nil }, send: func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
			key = cacheKey(c) // the last call is the reader's
			return first.send(ctx, c)
		}}, nil
	}
	const finding = "sink-1  probable  sqli  app.py:10"
	wantCode, out, errOut := runScanWith(deps, "scan", "--config", cfg)
	if wantCode != exitcode.GateExceeded || !strings.Contains(out, finding) {
		t.Fatalf("clean scan: exit %d\n%s\n%s", wantCode, out, errOut)
	}
	store, err := state.OpenUser(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.Record(key, errorPage.Body); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name string
		args []string
		code int
		sent int
	}{
		{"replay", []string{"--replay"}, exitcode.Incomplete, 0},
		{"live", nil, wantCode, 1},
		{"live again", nil, wantCode, 0},
	} {
		m := &flakyModel{}
		code, out, errOut := runScanWith(flakyDeps(m), append([]string{"scan", "--config", cfg}, step.args...)...)
		if code != step.code || m.calls != step.sent || (code == wantCode && !strings.Contains(out, finding)) {
			t.Errorf("%s: exit %d after %d calls, want %d after %d\n%s\n%s", step.name, code, m.calls, step.code, step.sent, out, errOut)
		}
	}
}
