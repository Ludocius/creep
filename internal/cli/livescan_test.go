package cli

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	mathrand "math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/termview"
)

// What the live line writes around the trail (termview's own sequences).
const (
	ansiUp     = "\x1b[1A\r"
	ansiErase  = "\x1b[K"
	ansiNoWrap = "\x1b[?7l"
)

// liveDeps makes deps treat every output as a terminal that shows it all.
func liveDeps(deps scanDeps) scanDeps {
	deps.terminal = func(io.Writer) termview.Info { return termview.Info{TTY: true, ANSI: true, UTF8: true} }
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
				sameRandomness(t)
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
			slices.Sort(onSent) // calls may end in another order
			slices.Sort(offSent)
			if len(offSent) == 0 || !slices.Equal(onSent, offSent) {
				t.Errorf("sent\n%q\nwant\n%q", onSent, offSent)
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

// Acceptance (#809): through the production gateway, egress.log holds the
// same entries with the animation on and off, apart from times and IDs.
func TestAnimationKeepsEgressLog(t *testing.T) {
	run := newFixtureRun(t, 9, map[string]string{"sql_injection": "vulnerable"})
	scan := func(deps scanDeps) []string {
		if err := os.RemoveAll(stateDir); err != nil {
			t.Fatal(err)
		}
		sameRandomness(t)
		if code, out, stderr := runScanWith(deps, "scan", "--config", run.cfg); code != exitcode.GateExceeded {
			t.Fatalf("exit %d\n%s\n%s", code, out, stderr)
		}
		return egressEntries(t)
	}
	scan(productionTransport()) // creates the user's state key, which draws randomness too
	off, on := scan(productionTransport()), scan(liveDeps(productionTransport()))
	if len(off) == 0 || !slices.Equal(on, off) {
		t.Errorf("egress.log with the animation:\n%s\nwithout:\n%s", strings.Join(on, "\n"), strings.Join(off, "\n"))
	}
}

// sameRandomness restarts crypto/rand from a fixed seed for the test. Each
// scan draws the seed of discovery's canary from it, so only with it do two
// scans send the same bytes.
func sameRandomness(t *testing.T) {
	old := rand.Reader
	t.Cleanup(func() { rand.Reader = old })
	rand.Reader = &lockedReader{r: mathrand.NewChaCha8([32]byte{'c', 'r', 'e', 'e', 'p'})}
}

type lockedReader struct {
	mu sync.Mutex
	r  io.Reader
}

func (l *lockedReader) Read(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.r.Read(p)
}

// egressEntries are the lines of the only run's egress.log without what
// differs between any two runs, sorted: calls may end in another order.
func egressEntries(t *testing.T) []string {
	t.Helper()
	logs, err := filepath.Glob(filepath.Join(stateDir, "runs", "*", "egress.log"))
	if err != nil || len(logs) != 1 {
		t.Fatalf("egress logs %v, %v", logs, err)
	}
	data, err := os.ReadFile(logs[0])
	if err != nil {
		t.Fatal(err)
	}
	var entries []string
	for line := range strings.Lines(string(data)) {
		var entry map[string]any
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{"id", "time", "payload_file"} {
			delete(entry, k)
		}
		entries = append(entries, fmt.Sprint(entry))
	}
	slices.Sort(entries)
	return entries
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
