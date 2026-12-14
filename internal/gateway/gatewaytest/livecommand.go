package gatewaytest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/presets"
)

// A live recording from a command model (#385, ADR 0038 amendment): the
// maintainer's own logged-in model CLI, named by an embedded preset, never
// a free command line. CREEP_LIVE_COMMAND_ENV lists, comma-separated, the
// env names the CLI gets beyond the gateway's base set, as model.env does
// (for claude-code, ANTHROPIC_MODEL picks the model).
const (
	LivePresetEnv     = "CREEP_LIVE_PRESET"
	LiveCommandEnvEnv = "CREEP_LIVE_COMMAND_ENV"
)

// ErrLivePreset means a live preset may read the host or was never checked
// with the real CLI, so it cannot answer a recording.
var ErrLivePreset = errors.New("live preset must be verified and read no host files")

// Command limits of a live recording: a reader call on a cloud CLI.
const (
	liveCommandTimeout = 10 * time.Minute
	liveCommandOutput  = 1 << 20
)

// commandFromEnv resolves a live command model from an embedded preset.
// An endpoint next to a preset is an error: one recording, one model.
func commandFromEnv(s LiveSettings, preset string) (LiveSettings, bool, error) {
	if s.Endpoint != "" {
		return LiveSettings{}, false, fmt.Errorf("%s and %s are both set", LivePresetEnv, LiveEndpointEnv)
	}
	if s.Model == "" {
		return LiveSettings{}, false, fmt.Errorf("%s is set without %s", LivePresetEnv, LiveModelEnv)
	}
	p, err := presets.Lookup(preset)
	if err != nil {
		return LiveSettings{}, false, err
	}
	return commandFromPreset(s, p)
}

// commandFromPreset is commandFromEnv once the preset is looked up: only a
// verified preset that reads no host files may answer a recording.
func commandFromPreset(s LiveSettings, p presets.Preset) (LiveSettings, bool, error) {
	preset := p.Name
	if !p.IsVerified() || p.HostReads != presets.HostReadsNone {
		return LiveSettings{}, false, fmt.Errorf("%w: %q", ErrLivePreset, preset)
	}
	run, err := p.CommandLine(s.Model)
	if err != nil {
		return LiveSettings{}, false, err
	}
	s.Preset, s.Run, s.Env, s.Envelope = preset, run, envNames(os.Getenv(LiveCommandEnvEnv)), p.Output
	return s, true, nil
}

func envNames(list string) []string {
	var names []string
	for _, n := range strings.Split(list, ",") {
		if n = strings.TrimSpace(n); n != "" {
			names = append(names, n)
		}
	}
	return names
}

// LiveCLI is an open live command model.
type LiveCLI struct {
	Command *gateway.Command
	// Exec runs a call through gateway.EgressLog.Exec and returns the
	// CLI's stdout unchecked: for the tool canary, whose replies are never
	// recorded (a CLI may name its own working directory in them).
	Exec func(context.Context, gateway.Call) (*gateway.Reply, error)
	// Send is Exec for a reply that will be recorded: the preset's
	// envelope reduced to what its parser reads, refused when
	// CheckEnvelopeReplyHygiene rejects it (RecordedCommandReply, #644).
	Send func(context.Context, gateway.Call) (*gateway.Reply, error)
}

// LiveCommand opens s's command model. Every call runs through
// gateway.EgressLog.Exec: consent for the command's endpoint alone, a
// bounded budget, egress.log in a temporary run directory, an empty
// private working directory (a file left there is tool use and fails the
// call). Exec returns the CLI's stdout byte for byte. The caller runs the
// tool canary (models.Canary) with Exec before any test-app text, then
// records with Send.
func LiveCommand(tb testing.TB, s LiveSettings) LiveCLI {
	tb.Helper()
	cmd, err := gateway.NewCommand(gateway.CommandOptions{
		Run: s.Run, Env: s.Env, Getenv: os.Getenv,
		Timeout: liveCommandTimeout, MaxOutputBytes: liveCommandOutput,
	})
	if err != nil {
		tb.Fatal(err)
	}
	log := liveLog(tb, cmd.Endpoint())
	exec := func(ctx context.Context, call gateway.Call) (*gateway.Reply, error) {
		return log.Exec(ctx, cmd, call)
	}
	send := func(ctx context.Context, call gateway.Call) (*gateway.Reply, error) {
		r, err := exec(ctx, call)
		if err != nil {
			return nil, err
		}
		return RecordedCommandReply(s.Envelope, s.Reduce, r)
	}
	return LiveCLI{Command: cmd, Exec: exec, Send: send}
}

// homePath finds a user's home directory, which names the account: a
// Windows profile, a macOS or Linux home.
var homePath = regexp.MustCompile(`(?i)([a-z]:\\{1,2}users\\{1,2}|/users/|/home/)[^\s"\\/]+`)

// CheckCommandReplyHygiene is CheckReplyHygiene for a command model's
// stdout: no endpoint, key, home path or session field (#644) anywhere,
// and when it is a JSON object, no provider field or response ID either.
// An envelope is checked further by CheckEnvelopeReplyHygiene.
// A reply that is not JSON stays recordable: the reader's refusal of it is
// the model's outcome.
func CheckCommandReplyHygiene(body []byte) error {
	if err := checkEndpoints(string(body)); err != nil {
		return err
	}
	if keyPattern.Match(body) {
		return errors.New("reply holds something shaped like a key")
	}
	if m := homePath.Find(body); m != nil {
		return fmt.Errorf("reply holds a home path: %q", m)
	}
	if f := sessionField(body); f != "" {
		return fmt.Errorf("%w: %q", errSessionField, f)
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(body, &top) != nil {
		return nil
	}
	for _, f := range forbiddenFields {
		if _, ok := top[f]; ok {
			return fmt.Errorf("reply holds the field %q", f)
		}
	}
	return checkID(top["id"])
}
