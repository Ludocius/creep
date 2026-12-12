package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
)

// startMarkerFlag puts this test binary in a helper mode: started with it,
// the binary writes a file in the directory that follows and exits. A
// model.run of `<binary> -creep-start-marker <dir>` so proves whether a
// command started the model CLI, whatever environment it was given.
const startMarkerFlag = "-creep-start-marker"

func startMarker(args []string) (string, bool) {
	i := slices.Index(args, startMarkerFlag)
	if i < 0 || i+1 >= len(args) {
		return "", false
	}
	return args[i+1], true
}

func markStart(dir string) int {
	// G703: dir is the test's own t.TempDir(), passed in model.run.
	if err := os.WriteFile(filepath.Join(dir, "started"), []byte("started"), 0o600); err != nil { //nolint:gosec
		return 1
	}
	return 0
}

// A1 (#478 review): estimate resolves a command model's program to find
// its endpoint and cache keys, and never starts it, in any mode.
func TestEstimateNeverStartsTheModelCommand(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		model string
		args  []string
	}{
		{"command", "", nil},
		{"named command", "  name: claude-code\n", nil},
		{"recalibrate", "", []string{"--recalibrate"}},
		{"stability", "", []string{"--stability", "2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": "@flask"}, "")
			marker := t.TempDir()
			run := fmt.Sprintf(`"%s" %s "%s"`, self, startMarkerFlag, marker)
			// The program resolves, so the estimate measures it as itself.
			if commandEndpointOf(config.Model{Run: run, TimeoutSeconds: 60, MaxOutputBytes: 1 << 20}) == unresolvedCommand {
				t.Fatal("the helper command does not resolve")
			}
			data := fmt.Sprintf("model:\n  contract: command\n  run: '%s'\n%s", run, tt.model)
			if err := os.WriteFile(cfg, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			args := append([]string{"estimate", "--config", cfg}, tt.args...)
			code, out, errOut := runScanWith(offlineDeps(t, true), args...)
			if code != exitcode.OK || !strings.Contains(out, "tier S:") || !strings.Contains(out, "tier L:") {
				t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
			}
			if entries, err := os.ReadDir(marker); err != nil || len(entries) != 0 {
				t.Fatalf("estimate started the model command: %v %v", entries, err)
			}
		})
	}
}
