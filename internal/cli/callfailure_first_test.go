package cli

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
)

const cliAdvice = "; creep never shows the CLI's own output, so run the CLI by hand to see why: a usage limit or an expired login are common causes"

// Acceptance (#834): a CLI at its usage limit fails the first call a user
// makes. scan and doctor then give the advice of #825, once, after the same
// error and with the same exit code, and show nothing the CLI printed; the
// call is sent once and counted as failed.
func TestFirstCallFailureIsAdvised(t *testing.T) {
	tests := []struct {
		name, mode, command string
		calibrate           error
		prefix, stats       string
	}{
		{"scan canary", "down", "scan", nil, "creep scan: tool canary: ", "model requests: 0 (1 sent, 0 from cache, 1 failed;"},
		{"scan calibration", "answer", "scan", fmt.Errorf("calibrate task: %w", &gateway.CommandExitError{Code: 1}), "creep scan: calibration: ", "model requests: 0 (1 sent, 0 from cache, 0 failed;"},
		{"doctor canary", "down", "doctor", nil, "creep doctor: tool canary: ", ""},
		{"doctor probe", "downlater", "doctor", nil, "creep doctor: model probe: ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, prompts := commandScan(t, tt.mode, "")
			deps := commandDeps()
			deps.calibrate = fixedCalibration(calibrate.TierM, tt.calibrate)
			args := []string{tt.command, "--config", cfg}
			if tt.command == "scan" {
				args = append(args, "--stats")
			}
			code, out, errOut := runScanWith(deps, args...)
			if code != exitcode.ModelOrSandbox || !strings.Contains(errOut, tt.prefix) {
				t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
			}
			if strings.Count(errOut, "exited with status 1"+cliAdvice+"\n") != 1 || !strings.Contains(errOut, tt.stats) {
				t.Errorf("want the advice once and %q:\n%s", tt.stats, errOut)
			}
			if strings.Contains(out+errOut, "ZZQUOTA") {
				t.Errorf("the CLI's output was shown:\n%s\n%s", out, errOut)
			}
			if sent, want := len(savedPrompts(t, prompts)), 1; tt.mode == "down" && sent != want {
				t.Errorf("%d calls, want %d: the canary is not tried again", sent, want)
			}
		})
	}
}

// A status whose meaning is known (#418) says that in scan as in doctor,
// not the guess of a usage limit.
func TestKnownExitKeepsItsMeaning(t *testing.T) {
	cfg := presetDoctor(t, "gemini", "gemini", "exit41")
	for _, command := range []string{"scan", "doctor"} {
		code, _, errOut := runScanWith(commandDeps(), command, "--config", cfg)
		if code != exitcode.ModelOrSandbox || strings.Count(errOut, "(gemini exit 41: authentication failed") != 1 || strings.Contains(errOut, "by hand") {
			t.Errorf("%s: exit %d\n%s", command, code, errOut)
		}
	}
}

// Protection (#834): a CLI that used its tools keeps its own message and
// exit code, and is not sent to check its usage limit.
func TestToolsEnabledKeepsItsMessage(t *testing.T) {
	for _, command := range []string{"scan", "doctor"} {
		cfg, _ := commandScan(t, "obey", "")
		code, _, errOut := runScanWith(commandDeps(), command, "--config", cfg)
		if code != exitcode.ModelOrSandbox || !strings.Contains(errOut, "has tools enabled") || strings.Contains(errOut, "by hand") {
			t.Errorf("%s: exit %d\n%s", command, code, errOut)
		}
	}
}

// Only a failure whose message leaves the operator without a next step is
// advised, and the error and its exit code stay what they were.
func TestAdviseCall(t *testing.T) {
	cli := modelLink{command: &gateway.Command{}}
	consent := &gateway.ConsentError{Endpoint: "x", Err: gateway.ErrNoConsent}
	tests := []struct {
		name string
		link modelLink
		err  error
		want string // what is added
	}{
		{"exit", cli, exited, cliAdvice},
		{"timeout", cli, gateway.ErrCommandTimeout, "; raise model.timeout_seconds in your user config if the model needs longer, or run the CLI by hand to see whether it hangs"},
		{"error in its reply", cli, models.ErrCommandReported, cliAdvice},
		{"exit, log not written", cli, errors.Join(exited, gateway.ErrEgressLog), cliAdvice + "; also check that the disk is not full and that .creep can be written"},
		{"endpoint 429", modelLink{}, &models.StatusError{Status: 429}, "; check the provider's rate and usage limits"},
		{"endpoint 401", modelLink{}, &models.StatusError{Status: 401}, "; check CREEP_API_KEY and the account's access to the model"},
		{"endpoint 500", modelLink{}, &models.StatusError{Status: 500}, ""},
		{"endpoint's malformed reply", modelLink{}, models.ErrMalformedReply, ""},
		{"no consent", cli, consent, ""},
		{"tools enabled", cli, &models.ToolsEnabledError{Program: "x"}, ""},
		{"tool use later", cli, &gateway.ToolUseError{}, ""},
		{"another error", cli, errors.New("calibration cache"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := adviseCall(tt.link, tt.err)
			if !errors.Is(got, tt.err) || failureCode(got) != failureCode(tt.err) || got.Error() != tt.err.Error()+tt.want {
				t.Errorf("%v (exit %d), want %q added to %v (exit %d)", got, failureCode(got), tt.want, tt.err, failureCode(tt.err))
			}
		})
	}
	if adviseCall(cli, nil) != nil {
		t.Error("success became an error")
	}
}
