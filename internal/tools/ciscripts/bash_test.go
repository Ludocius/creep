package ciscripts

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

// result is what a script run left behind.
type result struct {
	code int
	out  string
}

// fakes writes each fake program into a fresh directory and returns it, to
// go first on PATH.
func fakes(t *testing.T, programs map[string]string) string {
	t.Helper()
	bin := t.TempDir()
	for name, body := range programs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o700); err != nil { //nolint:gosec // G306: the fake must be executable
			t.Fatal(err)
		}
	}
	return bin
}

// runBash runs the script under bash in dir with bin first on PATH and env
// added to a minimal environment.
func runBash(t *testing.T, script, dir, bin string, env map[string]string, args ...string) result {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the CI scripts run on Linux; CI tests them on Linux")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	path, err := filepath.Abs(script)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bash, append([]string{path}, args...)...) //nolint:gosec // G204: the script under test, by fixed name
	cmd.Dir = dir
	cmd.Env = []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir()}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	r := result{out: string(out)}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
	case err != nil:
		t.Fatal(err)
	}
	return r
}

func readIfExists(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // G304: a fake's own output under t.TempDir()
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
