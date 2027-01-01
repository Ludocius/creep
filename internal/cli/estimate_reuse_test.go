package cli

import (
	"bytes"
	"context"
	"io"
	"regexp"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/redact"
)

var detectionsLine = regexp.MustCompile(`(\d+) redaction detections`)

// Acceptance (#823): with no cached calibration, so all three tiers run,
// an estimate detects each distinct content once, whatever the tiers, the
// slices and the copies of a file.
func TestEstimateDetectsEachContentOnce(t *testing.T) {
	files := map[string]string{"app.py": "@flask", "copy/app.py": "@flask", "app.js": "@express", "util.py": "def f():\n    return 1\n"}
	cfg := scanRepo(t, files, "log:\n  level: debug\n")
	code, out, errOut := runScanWith(offlineDeps(t, false), "estimate", "--config", cfg)
	if code != exitcode.OK {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if m := detectionsLine.FindStringSubmatch(errOut); m == nil || m[1] != "3" {
		t.Errorf("detections = %q, want 3 (4 files, 3 contents)\n%s", m, errOut)
	}
}

// Protection (#823): the slicer of a scan reuses the detections of
// discovery, so the scan detects each distinct content once too.
func TestScanDetectsEachContentOnce(t *testing.T) {
	files := map[string]string{"app.py": "@flask", "copy/app.py": "@flask", "util.py": "def f():\n    return 1\n"}
	cfg := scanRepo(t, files, "log:\n  level: debug\n")
	m := vulnerableSQL()
	code, out, errOut := runScanWith(fakeDeps(m, calibrate.TierL), "scan", "--config", cfg)
	if code != exitcode.OK && code != exitcode.GateExceeded {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	if got := detectionsLine.FindStringSubmatch(errOut); got == nil || got[1] != "2" {
		t.Errorf("detections = %q, want 2 (3 files, 2 contents)\n%s", got, errOut)
	}
}

// Acceptance (#823): the estimate prints the same bytes when its tiers
// share detections as when every read detects afresh.
func TestEstimateSameOutputWithoutReuse(t *testing.T) {
	const secret = "Q7xZ9kLm" + "P4r2Wv8s"
	tests := []struct {
		name  string
		files map[string]string
	}{
		{"test apps", map[string]string{"app.py": "@flask", "app.js": "@express"}},
		{"secret first seen in an earlier file", map[string]string{"a.py": "token = \"" + secret + "\"\n", "b.py": "# " + secret + "\n", "app.py": "@flask"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, tt.files, "")
			print := func(d *redact.Detections) string {
				e := env{stderr: io.Discard, opts: globalOptions{configPath: cfg, stability: 1}, deps: offlineDeps(t, false)}
				est, err := newEstimate(e, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer est.close()
				est.detections = d
				if err := est.run(context.Background(), e.deps); err != nil {
					t.Fatal(err)
				}
				var out bytes.Buffer
				printEstimate(&out, est)
				return out.String()
			}
			if got, want := print(new(redact.Detections)), print(nil); got != want {
				t.Errorf("with reuse:\n%s\nwithout:\n%s", got, want)
			}
		})
	}
}
