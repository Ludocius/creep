package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
)

// liveDeps makes deps treat every output as a terminal that shows it all.
func liveDeps(deps scanDeps) scanDeps {
	deps.terminal = func(io.Writer) termInfo { return termInfo{tty: true, ansi: true, utf8: true} }
	return deps
}

// Acceptance (#809): the animation changes no finding, exit code or report,
// and what was sent is the same; stderr without the trail and its styling
// holds the same messages in the same order.
func TestAnimationChangesNothing(t *testing.T) {
	tests := []struct {
		name string
		m    fakeModel
		want string // the trail's last line
	}{
		{"clean", fakeModel{}, "report ●●   done · "},
		{"gate exceeded", fakeModel{verdict: map[string]string{"sql_injection": "vulnerable"}}, "report ●●   done · "},
		{"stopped", fakeModel{fail: map[string]error{"ssrf": errors.New("reset")}}, "stopped: a model request failed · "},
		{"budget", fakeModel{fail: map[string]error{"ssrf": fmt.Errorf("send: %w", gateway.ErrBudgetExhausted)}}, "stopped: budget ran out · "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pkgDir, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			run := func(live bool) (code int, stderr string, payloads []string, rep string) {
				t.Chdir(pkgDir) // where scanRepo finds the test apps
				cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
				writeUserConfig(t, "")
				m := tt.m
				deps := fakeDeps(&m, calibrate.TierM)
				deps.connect = recordingConnect(m.send, &payloads)
				if live {
					deps = liveDeps(deps)
				}
				code, _, stderr = runScanWith(deps, "scan", "--config", cfg)
				data, err := os.ReadFile(filepath.Join(stateDir, "report.json"))
				if err != nil {
					t.Fatal(err)
				}
				return code, stderr, payloads, string(data)
			}
			offCode, offErr, offSent, offRep := run(false)
			onCode, onErr, onSent, onRep := run(true)
			if onCode != offCode || onRep != offRep {
				t.Errorf("exit %d and %d; report\n%s\nwant\n%s", onCode, offCode, onRep, offRep)
			}
			if len(onSent) != len(offSent) || len(offSent) == 0 {
				t.Errorf("%d requests, want %d", len(onSent), len(offSent))
			}
			if !strings.Contains(stripColor(onErr), tt.want) {
				t.Errorf("no last line %q in\n%q", tt.want, onErr)
			}
			if got := withoutTrail(onErr); got != offErr {
				t.Errorf("messages\n%q\nwant\n%q", got, offErr)
			}
		})
	}
}

// withoutTrail removes what the live line adds to stderr.
func withoutTrail(s string) string {
	s = regexp.MustCompile(regexp.QuoteMeta(ansiNoWrap)+`[^\n]*\n`).ReplaceAllString(s, "")
	return stripColor(strings.NewReplacer(ansiUp, "", ansiErase, "").Replace(s))
}

// recordingConnect is a link over send that keeps each payload it sent.
func recordingConnect(send func(context.Context, gateway.Call) (*gateway.Reply, error), payloads *[]string) func(r *config.Resolved, runDir string, stderr io.Writer) (modelLink, error) {
	return func(*config.Resolved, string, io.Writer) (modelLink, error) {
		return modelLink{close: func() error { return nil }, send: func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
			*payloads = append(*payloads, string(c.Payload))
			return send(ctx, c)
		}}, nil
	}
}

// A run that fails before its report ends the trail with fixed words above
// the error, and warn or error on --log-level keeps the trail off.
func TestLiveScanFailure(t *testing.T) {
	cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
	writeUserConfig(t, "")
	deps := liveDeps(fakeDeps(&fakeModel{}, calibrate.TierM))
	deps.calibrate = fixedCalibration(calibrate.TierM, errors.New("boom in src/x.py"))
	code, _, stderr := runScanWith(deps, "scan", "--config", cfg)
	trailEnd, message, ok := strings.Cut(stripColor(stderr), "stopped: model or sandbox error")
	if code != exitcode.ModelOrSandbox || !ok || strings.Contains(trailEnd, "boom") || !strings.HasSuffix(message, "creep scan: calibration: boom in src/x.py\n") {
		t.Errorf("exit %d\n%q", code, stderr)
	}
	_, _, stderr = runScanWith(deps, "scan", "--config", cfg, "--log-level", "warn")
	if strings.Contains(stderr, ansiNoWrap) {
		t.Errorf("a trail at --log-level warn:\n%q", stderr)
	}
}
