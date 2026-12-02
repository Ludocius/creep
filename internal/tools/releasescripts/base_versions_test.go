package releasescripts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Protection (v0.7 review N1): a pull request that moves the cask or
// manifest back to an older genuine release passes the pin check, since
// those pins are that release's own; given the base branch's files,
// --check-pins refuses a lower version, or the same version with other
// bytes, and accepts a newer one, the same files, or a base without them.
func TestCheckPinsRefusesDowngradeFromBase(t *testing.T) {
	tests := []struct {
		name, base, edit string // base: the release the base branch holds, "" none, "same" these files
		code             int
		want             string
	}{
		{name: "base older", base: "v0.4.0", want: "pin the archives"},
		{name: "base holds these files", base: "same", want: "pin the archives"},
		{name: "base holds no files", want: "pin the archives"},
		{name: "base newer", base: "v0.10.0", code: 1, want: "refusing a downgrade"},
		{name: "same version, other bytes", base: "same", edit: "# edited\n", code: 1, want: "already holds 0.5.0 with other content"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dist, base := t.TempDir(), t.TempDir()
			writeDist(t, dist, "v0.5.0")
			if tt.base != "" {
				for repoPath, distPath := range map[string]string{repoCask: caskPath, repoManifest: scoopPath} {
					src := remote(t, dist, tt.base, distPath)
					mustWrite(t, filepath.Join(base, repoPath), readFile(t, src)+tt.edit)
				}
			}
			r := runScript(t, nil, "--check-pins", "v0.5.0", "0.5.0", dist, base)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) || r.calls != "" {
				t.Fatalf("exit %d, want %d with %q, gh calls %q:\n%s", r.code, tt.code, tt.want, r.calls, r.out)
			}
		})
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: files the test wrote
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
