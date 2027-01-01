package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/report"
)

// cliQuota is what a model CLI says on its own output when it fails: creep
// must never show it.
const cliQuota = "You've hit your usage limit \x1b[31mZZQUOTA"

// flakyModel is a fakeModel whose calls of one purpose fail from the
// at-th on, as often as fails says; the others reach the fake.
type flakyModel struct {
	fakeModel
	purpose   string
	at, fails int // 1-based; fails calls in a row, a negative number for good
	reply     *gateway.Reply
	err       error
	seen      map[string]int // calls per purpose, failed ones included
}

func (m *flakyModel) send(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
	if m.seen == nil {
		m.seen = map[string]int{}
	}
	m.seen[c.Purpose]++
	n := m.seen[c.Purpose]
	if c.Purpose == m.purpose && n >= m.at && (m.fails < 0 || n < m.at+m.fails) {
		return m.reply, m.err
	}
	return m.fakeModel.send(ctx, c)
}

func flakyDeps(m *flakyModel) scanDeps {
	m.verdict = map[string]string{"sql_injection": "vulnerable"}
	deps := fakeDeps(&m.fakeModel, calibrate.TierM)
	deps.connect = func(*config.Resolved, string, io.Writer) (modelLink, error) {
		return modelLink{send: m.send, close: func() error { return nil }}, nil
	}
	return deps
}

// manyFiles fills three discovery batches, one sink per file. The table
// name differs, so no request is served the reply of another file's.
func manyFiles() map[string]string {
	files := map[string]string{}
	for i := range 17 {
		files[fmt.Sprintf("f%02d.py", i)] = strings.Replace(leakyApp, "FROM t ", fmt.Sprintf("FROM t%d ", i), 1)
	}
	return files
}

// triedAgain ends the line that says, once per phase, that a call is sent
// again (#832 review T3).
const triedAgain = ": a model call failed; trying it again, at most 2 more times, each counted in the budget\n"

// errDisk is a real file error, as the one that stops egress.log.
var errDisk = func() error { _, err := os.Stat("no-such-dir/ZZBODY"); return err }()

var (
	exited   = &gateway.CommandExitError{Code: 1}
	overload = &gateway.Reply{Status: 429, Body: []byte(`{"error":"ZZBODY slow down"}`)}
	// errorPage is an HTTP 200 that is not the contract's reply.
	errorPage = &gateway.Reply{Status: 200, Body: []byte(`{"error":"ZZBODY overloaded"}`)}
)

// Acceptance (#825): but for one line on stderr, a failure that passes
// leaves the run as if it had not
// happened: the same exit code, text and reports, in either phase, after
// one or two failed tries.
func TestPassingFailureChangesNothing(t *testing.T) {
	files := manyFiles()
	wantCode, wantOut, wantErr := runScanWith(flakyDeps(&flakyModel{}), "scan", "--config", scanRepo(t, files, ""))
	wantReports := readReports(t)
	if wantCode != exitcode.GateExceeded {
		t.Fatalf("clean run: exit %d\n%s\n%s", wantCode, wantOut, wantErr)
	}
	tests := []struct {
		name string
		m    *flakyModel
	}{
		{"first discovery call exits", &flakyModel{purpose: "discover", at: 1, fails: 1, err: exited}},
		{"last discovery batch answers 429 twice", &flakyModel{purpose: "discover", at: 3, fails: 2, reply: overload}},
		{"first reader call exits", &flakyModel{purpose: "reader", at: 1, fails: 1, err: exited}},
		{"later reader call times out twice", &flakyModel{purpose: "reader", at: 5, fails: 2, err: gateway.ErrCommandTimeout}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errOut := runScanWith(flakyDeps(tt.m), "scan", "--config", scanRepo(t, files, ""))
			again := "creep scan: " + map[string]string{"discover": "discovery", "reader": "the reader"}[tt.m.purpose] + triedAgain
			if strings.Count(errOut, again) != 1 {
				t.Errorf("stderr does not say once that a call is tried again:\n%s", errOut)
			}
			errOut = strings.Replace(errOut, again, "", 1)
			if code != wantCode || out != wantOut || errOut != wantErr {
				t.Fatalf("exit %d, want %d\n%s\nwant:\n%s\nstderr:\n%s", code, wantCode, out, wantOut, errOut)
			}
			for name, got := range readReports(t) {
				if got != wantReports[name] {
					t.Errorf("%s differs from the clean run's", name)
				}
			}
			if got := tt.m.seen["discover"]; tt.m.purpose == "discover" && got != 3+tt.m.fails {
				t.Errorf("%d discovery calls, want the 3 batches and the %d failed tries", got, tt.m.fails)
			}
		})
	}
}

// Acceptance (#825): a call that always fails stops its phase after the
// fixed tries, exits 4 and says why once, with no text of the endpoint or
// the CLI; a permanent failure is sent once. Then the claim the line
// makes: with the cause gone, a second scan is served every call the
// first one finished, and sends only the rest.
func TestLastingFailureStopsThePhase(t *testing.T) {
	const tries = 3 // the first send and failedCallWaits
	const again = "scan again: the finished calls are served from .creep/cache and not sent again"
	tests := []struct {
		name  string
		m     *flakyModel
		tries int
		want  string
	}{
		{"discovery exits", &flakyModel{purpose: "discover", at: 2, err: exited}, tries, "creep scan: discovery stopped: the model command exited with status 1; "},
		{"reader exits", &flakyModel{purpose: "reader", at: 4, err: exited}, tries, "creep scan: the reader stopped: the model command exited with status 1; "},
		{"reader 429", &flakyModel{purpose: "reader", at: 1, reply: overload}, tries, "the endpoint answered 429; check the provider's rate and usage limits"},
		{"discovery 401", &flakyModel{purpose: "discover", at: 1, reply: &gateway.Reply{Status: 401, Body: overload.Body}}, 1, "the endpoint answered 401; check CREEP_API_KEY"},
		{"reader tool use", &flakyModel{purpose: "reader", at: 2, err: &gateway.ToolUseError{Created: []string{"ZZBODY"}}}, 1, "so it has tools enabled; turn its tools off"},
		{"reader exits, log not written", &flakyModel{purpose: "reader", at: 2, err: errors.Join(exited, fmt.Errorf("%w: ZZBODY", gateway.ErrEgressLog), errDisk)}, 1, "the reader stopped: the model command exited with status 1, and egress.log could not be written; creep never shows the CLI's own output, so run the CLI by hand to see why: a usage limit or an expired login are common causes; also check that the disk is not full and that .creep can be written. Once"},
		{"log not written", &flakyModel{purpose: "reader", at: 2, err: errors.Join(gateway.ErrEgressLog, errDisk)}, 1, "the reader stopped: a model call failed; run creep doctor"},
		{"discovery malformed", &flakyModel{purpose: "discover", at: 2, reply: errorPage}, 1, "the reply was not in the format of model.contract; check the endpoint"},
		{"reader malformed", &flakyModel{purpose: "reader", at: 5, reply: errorPage}, 1, "the reply was not in the format of model.contract; check the endpoint"},
		{"discovery allowlist", &flakyModel{purpose: "discover", at: 2, err: fmt.Errorf("ZZBODY: %w", gateway.ErrNotAllowed)}, 1, "discovery stopped: a model call failed; run creep doctor to check the model's settings"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, manyFiles(), "")
			tt.m.fails = -1
			code, out, errOut := runScanWith(flakyDeps(tt.m), "scan", "--log-level", "debug", "--config", cfg)
			if code != exitcode.Incomplete || tt.m.seen[tt.m.purpose] != tt.m.at-1+tt.tries {
				t.Fatalf("exit %d after %d %s calls, want %d after %d\n%s", code, tt.m.seen[tt.m.purpose], tt.m.purpose, exitcode.Incomplete, tt.m.at-1+tt.tries, errOut)
			}
			if strings.Count(errOut, tt.want) != 1 || strings.Count(errOut, " stopped: ") != 1 || strings.Count(errOut, again) != 1 {
				t.Errorf("stderr does not hold %q and the cache advice once:\n%s", tt.want, errOut)
			}
			if got := strings.Count(errOut, triedAgain); got != min(tt.tries-1, 1) {
				t.Errorf("%d lines say a call is tried again, after %d tries:\n%s", got, tt.tries, errOut)
			}
			if reports := readReports(t); strings.Contains(out+errOut+reports["report.json"]+reports["report.md"], "ZZBODY") {
				t.Errorf("the endpoint's text was shown:\n%s\n%s", out, errOut)
			}

			healthy := &flakyModel{}
			code, out, errOut = runScanWith(flakyDeps(healthy), "scan", "--config", cfg)
			if code != exitcode.GateExceeded || strings.Contains(errOut, " stopped: ") {
				t.Fatalf("second scan: exit %d\n%s\n%s", code, out, errOut)
			}
			first := tt.m.calls // those the fake answered
			clean := &flakyModel{}
			if runScanWith(flakyDeps(clean), "scan", "--config", scanRepo(t, manyFiles(), "")); first == 0 && tt.m.at > 1 || healthy.calls != clean.calls-first {
				t.Errorf("second scan sent %d calls; the first finished %d of %d", healthy.calls, first, clean.calls)
			}
		})
	}
}

// --record calls the model for every request, so the line must not promise
// the cache; a replay with no recording, which calls no model, prints none.
func TestFailureNoticeByMode(t *testing.T) {
	cfg := scanRepo(t, map[string]string{"app.py": leakyApp}, "")
	_, _, errOut := runScanWith(flakyDeps(&flakyModel{purpose: "discover", at: 1, fails: -1, err: exited}), "scan", "--record", "--config", cfg)
	if !strings.Contains(errOut, "exited with status 1") || strings.Contains(errOut, ".creep/cache") {
		t.Errorf("--record:\n%s", errOut)
	}
	code, _, errOut := runScanWith(flakyDeps(&flakyModel{}), "scan", "--replay", "--config", cfg)
	if code != exitcode.Incomplete || strings.Contains(errOut, " stopped: ") {
		t.Errorf("--replay: exit %d\n%s", code, errOut)
	}
}

// A replay calls no model, so a recorded failure is served once: it neither
// waits nor says the call is tried again (#832 review T6).
func TestReplayNeverRetries(t *testing.T) {
	for _, tt := range []struct {
		name  string
		opts  globalOptions
		calls int
	}{{"live", globalOptions{}, 3}, {"record", globalOptions{record: true}, 3}, {"replay", globalOptions{replay: true}, 1}} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			model, err := models.NewHTTP(modelOptions(config.Model{Contract: "openai", Endpoint: "https://models.example.invalid/v1", Name: "test-model"}, models.Key{},
				func(context.Context, gateway.Call) (*gateway.Reply, error) { calls++; return nil, exited }))
			if err != nil {
				t.Fatal(err)
			}
			var stderr bytes.Buffer
			s := &session{opts: tt.opts, model: model, cmd: "creep scan", log: newStderrLog(&stderr, "info"), deps: scanDeps{retryWait: noWait}}
			phase, _ := s.phaseModels("the reader")
			if _, err := models.Complete[map[string]any](t.Context(), phase, models.Request{Purpose: "reader", Prompt: "q", Schema: json.RawMessage(`{"type":"object"}`)}); err == nil {
				t.Fatal("a failed call was accepted")
			}
			if said := strings.Contains(stderr.String(), "trying it again"); calls != tt.calls || said != (tt.calls > 1) {
				t.Errorf("%d calls, said so %t; want %d calls\n%s", calls, said, tt.calls, stderr.String())
			}
		})
	}
}

// Every error a phase can stop on has a fixed text; an error's own words
// never reach it, and what the run already explains gets none.
func TestCallCause(t *testing.T) {
	budget := errors.Join(&gateway.BudgetError{Endpoint: "ZZ"}, gateway.ErrNotSent)
	tests := []struct {
		err  error
		want string
	}{
		{&gateway.CommandExitError{Code: -1}, "the model command did not start or was killed"},
		{errors.Join(budget, &gateway.CommandExitError{Code: 2}), "the model command exited with status 2"},
		{gateway.ErrCommandTimeout, "the model command ran past model.timeout_seconds"},
		{fmt.Errorf("ZZ: %w", models.ErrCommandReported), "the model command reported an error in its reply"},
		{&models.StatusError{Status: 503}, "the endpoint answered 503"},
		{fmt.Errorf("ZZ: %w", models.ErrMalformedReply), "the reply was not in the format of model.contract"},
		{fmt.Errorf("ZZ: %w", gateway.ErrNoReply), "the connection to the endpoint failed or timed out"},
		{&gateway.ConsentError{Endpoint: "ZZ", Err: gateway.ErrNoConsent}, "a model call failed"},
		{budget, ""},
	}
	for _, tt := range tests {
		if got := callCause(tt.err); got != tt.want {
			t.Errorf("callCause(%v) = %q, want %q", tt.err, got, tt.want)
		}
	}
}

// The CLI is blamed only for what the CLI did (#832 review A2).
func TestCallAdvice(t *testing.T) {
	const cli, endpoint, neutral = "run the CLI by hand", "check the endpoint", "check that .creep can be written"
	_, disk := os.Stat("no-such-dir/ZZ")
	tests := []struct {
		name    string
		err     error
		command bool
		want    string
	}{
		{"exit", exited, true, cli},
		{"timeout", gateway.ErrCommandTimeout, true, "raise model.timeout_seconds"},
		{"CLI error in its envelope", models.ErrCommandReported, true, cli},
		{"CLI's malformed reply", models.ErrMalformedReply, true, cli},
		{"endpoint's malformed reply", models.ErrMalformedReply, false, endpoint},
		{"503", &models.StatusError{Status: 503}, false, endpoint},
		{"no reply", gateway.ErrNoReply, false, endpoint},
		{"file error, CLI", disk, true, neutral},
		{"no consent, CLI", &gateway.ConsentError{Err: gateway.ErrNoConsent}, true, neutral},
		{"file error, endpoint", disk, false, neutral},
	}
	for _, tt := range tests {
		link := modelLink{}
		if tt.command {
			link.command = &gateway.Command{}
		}
		if got := callAdvice(tt.err, link); !strings.Contains(got, tt.want) || strings.Contains(got, "ZZ") {
			t.Errorf("%s: %q, want it to hold %q", tt.name, got, tt.want)
		}
	}
}

// Acceptance (#825): the scan deadline ends a wait at once, and the run
// says it was the deadline. The wait is an hour, so one that ignored the
// deadline would hang the test, not race it.
func TestDeadlineEndsTheWait(t *testing.T) {
	m := &flakyModel{purpose: "discover", at: 1, fails: -1, err: exited}
	deps := flakyDeps(m)
	deps.retryWait = func(ctx context.Context, _ time.Duration) error { return models.Wait(ctx, time.Hour) }
	code, _, errOut := runScanWith(deps, "scan", "--config", scanRepo(t, map[string]string{"app.py": leakyApp}, "budget:\n  max_seconds: 1\n"))
	if code != exitcode.Incomplete || m.seen["discover"] > 1 || !strings.Contains(errOut, "the scan deadline of 1 s") {
		t.Fatalf("exit %d after %d calls\n%s", code, m.seen["discover"], errOut)
	}
	if rep := readScanReport(t); rep.Run.Reason != string(report.SkipBudget) {
		t.Errorf("reason %q, want %q", rep.Run.Reason, report.SkipBudget)
	}
}

// Protection (#825, ADR 0014): through the real gateway and a real process,
// every try is its own consented call with its own egress.log request and
// result line, budget.max_calls bounds the tries, and nothing the CLI
// printed is shown. leakyApp makes one discovery and one reader question;
// the canary is the first call.
func TestRetriesGoThroughTheGateway(t *testing.T) {
	for _, tt := range []struct {
		maxCalls, readerCalls int
	}{{0, 3}, {4, 2}} {
		t.Run(fmt.Sprintf("max_calls %d", tt.maxCalls), func(t *testing.T) {
			cfg, _ := commandScan(t, "quota", "")
			if tt.maxCalls > 0 {
				appendConfig(t, cfg, fmt.Sprintf("budget:\n  max_calls: %d\n", tt.maxCalls))
			}
			deps := commandDeps()
			deps.retryWait = noWait
			code, out, errOut := runScanWith(deps, "scan", "--stats", "--config", cfg)
			if code != exitcode.Incomplete {
				t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
			}
			log, err := os.ReadFile(filepath.Join(stateDir, "runs", onlyRun(t), "egress.log"))
			if err != nil {
				t.Fatal(err)
			}
			requests, failed := bytes.Count(log, []byte(`"purpose":"reader"`)), bytes.Count(log, []byte(`"outcome":"command_failed"`))
			if requests != tt.readerCalls || failed != tt.readerCalls {
				t.Errorf("egress.log holds %d reader requests and %d command_failed results, want %d of each:\n%s", requests, failed, tt.readerCalls, log)
			}
			if strings.Count(errOut, "the reader stopped: the model command exited with status 7; creep never shows the CLI's own output") != 1 {
				t.Errorf("stderr does not say why once:\n%s", errOut)
			}
			if reports := readReports(t); strings.Contains(out+errOut+string(log)+reports["report.json"]+reports["report.md"], "ZZQUOTA") {
				t.Errorf("the CLI's output was shown:\n%s\n%s", out, errOut)
			}
		})
	}
}
