package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
)

// fieldModel answers as the model of the #478 field test did, on top of
// fakeModel: discovery proposes sinks in every repository file
// (sinks the tripwire never finds), and with invalid every reader
// reply fails its schema, so the client retries it.
type fieldModel struct {
	fake    fakeModel
	propose bool
	invalid bool
}

func (m *fieldModel) send(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
	answer, ok := discoveryAnswer(c.Payload, false)
	switch {
	case ok && m.propose:
		answer["sinks"] = append(answer["sinks"].([]any), proposedSinks(c.Payload)...)
	case !ok && m.invalid && hypothesisLine.Match(c.Payload):
		answer, ok = map[string]any{"verdict": "maybe"}, true
	}
	if !ok {
		return m.fake.send(ctx, c)
	}
	body, err := chatReply(answer)
	return &gateway.Reply{ID: "fake", Status: 200, Body: body}, err
}

// proposedSinks is a sink on the first line, which holds code, of each
// repository file section.
func proposedSinks(body []byte) []any {
	secs := discoverySections(userContent(body))
	canary, _, _, _ := canaryAt(secs)
	var sinks []any
	for _, s := range secs {
		for line := 1; s.num != canary && line <= min(len(s.lines), 1); line++ {
			sinks = append(sinks, map[string]any{"file": s.num, "line": line, "kind": "file", "entry": -1})
		}
	}
	return sinks
}

// keyedCalibration stands in for the user calibration cache: a scan
// stores its tier under the model's identity, settings and model.env, as
// calibrate.RunCached keys it, and a cache-only lookup under any other
// key misses.
type keyedCalibration struct {
	mu     sync.Mutex
	stored map[string]bool
}

func (k *keyedCalibration) calibrate(ctx context.Context, opts calibrate.CacheOptions) (calibrate.Calibration, error) {
	key, err := json.Marshal([]any{opts.Model.Identity(), opts.Model.Settings(), opts.ModelEnv})
	if err != nil {
		return calibrate.Calibration{}, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.stored[string(key)] {
		if opts.CacheOnly {
			return calibrate.Calibration{}, calibrate.ErrNotCached
		}
		k.stored[string(key)] = true
	}
	return fixedCalibration(calibrate.TierM, nil)(ctx, opts)
}

func fieldDeps(m *fieldModel, cal *keyedCalibration) scanDeps {
	return scanDeps{
		connect: func(*config.Resolved, string, io.Writer) (modelLink, error) {
			return modelLink{send: m.send, close: func() error { return nil }}, nil
		},
		calibrate: cal.calibrate,
	}
}

var calibrationCalls = regexp.MustCompile(`calibration: not cached: the scan calibrates first, at least (\d+) calls`)

var scanRequestsLine = regexp.MustCompile(`model requests: (\d+) \((\d+) sent, (\d+) from cache`)

// scanRequests runs a scan and returns its model requests: all, sent and
// served from .creep/cache.
func scanRequests(t *testing.T, deps scanDeps, args ...string) (total, sent, cached int) {
	t.Helper()
	code, out, errOut := runScanWith(deps, append([]string{"scan", "--stats"}, args...)...)
	m := scanRequestsLine.FindStringSubmatch(out + errOut)
	if m == nil || code == exitcode.ConfigError || code == exitcode.ModelOrSandbox {
		t.Fatalf("scan %v: exit %d, no request counts\n%s\n%s", args, code, out, errOut)
	}
	return atoi(t, m[1]), atoi(t, m[2]), atoi(t, m[3])
}

// estimateCalls returns the calls and cached calls of the tier row.
func estimateCalls(t *testing.T, deps scanDeps, cfg, label string) (calls, cached int, out string) {
	t.Helper()
	code, out, errOut := runScanWith(deps, "estimate", "--config", cfg)
	if code != exitcode.OK {
		t.Fatalf("estimate: exit %d\n%s\n%s", code, out, errOut)
	}
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(line, label+" "); ok {
			f := rowFields.Split(strings.TrimSpace(rest), -1)
			return atoi(t, f[0]), atoi(t, f[1]), out
		}
	}
	t.Fatalf("no %q row:\n%s", label, out)
	return 0, 0, ""
}

// Acceptance (#478): the estimate counts the calls the scan makes, model
// proposals and retries of invalid replies included, when the scan's
// replies are in .creep/cache: it reads the same request and calibration
// caches, and it matches a replayed scan of the same fixture call for
// call. Before the recording it counts fewer and says its calls are a
// lower bound, not a worst case.
func TestEstimateMatchesReplayedScan(t *testing.T) {
	tests := []struct {
		name  string
		model fieldModel
	}{
		{"tripwire only", fieldModel{}},
		{"model proposes sinks", fieldModel{propose: true}},
		{"invalid replies retried", fieldModel{invalid: true}},
		{"proposals and retries", fieldModel{propose: true, invalid: true}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": "@flask", "svc.kt": "class Svc {\n  fun run() = 1\n}\n"}, "")
			cal := &keyedCalibration{stored: map[string]bool{}}
			deps := fieldDeps(&tt.model, cal)
			before, _, out := estimateCalls(t, deps, cfg, "M")
			calibration := calibrationCalls.FindStringSubmatch(out)
			if calibration == nil || !strings.Contains(out, "calls are a lower bound, not a worst case") {
				t.Fatalf("estimate before any scan:\n%s", out)
			}
			before -= atoi(t, calibration[1]) // the fake scan calibrates without a model call
			total, sent, _ := scanRequests(t, deps, "--record", "--config", cfg)
			if total != sent || sent == 0 {
				t.Fatalf("recording scan: %d requests, %d sent", total, sent)
			}
			calls, cached, out := estimateCalls(t, deps, cfg, "M *")
			replayed, live, fromCache := scanRequests(t, deps, "--replay", "--config", cfg)
			if live != 0 || fromCache != replayed {
				t.Fatalf("replay sent %d of %d requests", live, replayed)
			}
			if calls != replayed || cached != replayed {
				t.Errorf("estimate %d calls, %d cached; replayed scan %d requests\n%s", calls, cached, replayed, out)
			}
			if !strings.Contains(out, "calibration: cached, tier M") {
				t.Errorf("cached calibration not found:\n%s", out)
			}
			if (tt.model.propose || tt.model.invalid) == (before >= replayed) {
				t.Errorf("estimate before the recording %d calls, scan %d: proposals and retries are what it cannot know\n%s", before, replayed, out)
			}
		})
	}
}

// The estimate's model is the scan's for calibration keys: the same
// identity and settings, whatever the contract (#478: a command model
// measured as openai, or with no retries, never found its calibration).
func TestMeasureModelIsTheScanModel(t *testing.T) {
	t.Setenv("CREEP_API_KEY", "test-key")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := config.Model{Contract: "command", Run: `"` + exe + `" -test.run=none`, TimeoutSeconds: 60, MaxOutputBytes: 1 << 20}
	tests := []struct {
		name string
		m    config.Model
	}{
		{"openai", config.Model{Contract: "openai", Endpoint: "https://models.example.invalid/v1", Name: "test-model"}},
		{"anthropic", config.Model{Contract: "anthropic", Endpoint: "https://models.example.invalid", Name: "claude"}},
		{"command", command},
		{"named command", func() config.Model { m := command; m.Name = "claude-code"; return m }()},
	}
	send := (&estimate.Meter{}).Send
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cmd *gateway.Command
			if tt.m.Contract == "command" {
				if cmd, err = newModelCommand(tt.m, os.Getenv); err != nil {
					t.Fatal(err)
				}
			}
			opts, err := sessionModelOptions(tt.m, cmd, send)
			if err != nil {
				t.Fatal(err)
			}
			scan, err := models.NewHTTP(opts)
			if err != nil {
				t.Fatal(err)
			}
			est, err := measureModel(tt.m, send)
			if err != nil {
				t.Fatal(err)
			}
			if est.Identity() != scan.Identity() || est.Settings() != scan.Settings() {
				t.Errorf("estimate %+v %+v, scan %+v %+v", est.Identity(), est.Settings(), scan.Identity(), scan.Settings())
			}
		})
	}
}

// A model CLI that cannot be resolved is measured under a placeholder
// endpoint no recording carries, and the estimate still runs.
func TestMeasureModelUnresolvedCommand(t *testing.T) {
	tests := []struct {
		name string
		run  string
	}{
		{"missing program", "creep-no-such-program-478"},
		{"empty run", ""},
		{"unbalanced quote", `"creep`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := config.Model{Contract: "command", Run: tt.run, TimeoutSeconds: 60, MaxOutputBytes: 1 << 20}
			h, err := measureModel(m, (&estimate.Meter{}).Send)
			if err != nil {
				t.Fatal(err)
			}
			if got := h.Identity().URL; got != unresolvedCommand {
				t.Errorf("endpoint %q, want %q", got, unresolvedCommand)
			}
		})
	}
}

type cannedAnswer struct {
	Verdict string `json:"verdict"`
}

func (a cannedAnswer) Validate() error {
	if a.Verdict != "ok" {
		return errors.New("verdict must be ok")
	}
	return nil
}

// The meter's canned replies decode in every contract's wire format, and a
// canned answer that fails the schema is invalid output, not a malformed
// envelope that would end the estimate.
func TestCannedReplyDecodes(t *testing.T) {
	tests := []struct {
		name    string
		m       config.Model
		answer  string
		invalid bool
	}{
		{"openai", config.Model{Contract: "openai"}, `{"verdict":"ok"}`, false},
		{"anthropic", config.Model{Contract: "anthropic"}, `{"verdict":"ok"}`, false},
		{"command", config.Model{Contract: "command", Run: "creep-no-such-program-478"}, `{"verdict":"ok"}`, false},
		{"no contract", config.Model{}, `{"verdict":"ok"}`, false},
		// A preset's CLI wraps its reply in its JSON envelope (v0.11 review
		// A6): a bare answer would be a malformed reply.
		{"claude-code preset", config.Model{Contract: "command", Preset: "claude-code"}, `{"verdict":"ok"}`, false},
		{"gemini preset", config.Model{Contract: "command", Preset: "gemini"}, `{"verdict":"ok"}`, false},
		{"claude-code preset invalid", config.Model{Contract: "command", Preset: "claude-code"}, unparsedAnswer, true},
		{"openai invalid", config.Model{Contract: "openai"}, unparsedAnswer, true},
		{"anthropic invalid", config.Model{Contract: "anthropic"}, unparsedAnswer, true},
		{"command invalid", config.Model{Contract: "command"}, unparsedAnswer, true},
	}
	schema := []byte(`{"type":"object","properties":{"verdict":{"type":"string"}},"required":["verdict"],"additionalProperties":false}`)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			est := &estimateRun{cfg: config.Config{Model: tt.m}}
			m := est.answering(tt.answer)
			opts := measureOptions(tt.m, m.Send)
			opts.Retries = 0
			h, err := models.NewHTTP(opts)
			if err != nil {
				t.Fatal(err)
			}
			got, err := models.Complete[cannedAnswer](context.Background(), h, models.Request{Purpose: "probe", Prompt: "x", Schema: schema})
			switch {
			case tt.invalid && !errors.Is(err, models.ErrInvalidOutput):
				t.Errorf("err %v, want invalid output", err)
			case !tt.invalid && (err != nil || got.Verdict != "ok"):
				t.Errorf("got %+v, %v", got, err)
			}
			if m.Calls != 1 || m.Cached != 0 {
				t.Errorf("meter counted %d calls, %d cached", m.Calls, m.Cached)
			}
		})
	}
}
