package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// realHome is HOME as the test process got it, before withTestHome moved
// it, for the live test's container engine (isolateLiveHome).
var realHome = os.Getenv("HOME")

// testHomeModel names a model, so a scan that reads this config opens its
// run (#783). The host is in a reserved domain, which never resolves.
const testHomeModel = "model:\n  contract: openai\n  endpoint: https://models.example.invalid/v1\n  name: test-model\n"

// withTestHome runs the package's tests with the user's home, config and
// cache directories in a temporary directory, so no test touches the real
// ~/.creep. Its user config sets a model: without one, a scan stops before
// it opens a run, and refuseLeakedState would miss a test that scans the
// source tree on a machine with no user config, such as a CI runner (#783).
func withTestHome(stderr io.Writer, run func() int) int {
	home, err := os.MkdirTemp("", "creep-cli-home-")
	if err != nil {
		fmt.Fprintf(stderr, "FAIL: internal/cli test home: %v\n", err)
		return 1
	}
	defer func() {
		if err := os.RemoveAll(home); err != nil {
			fmt.Fprintf(stderr, "internal/cli test home: %v\n", err)
		}
	}()
	if err := setTestHome(home); err != nil {
		fmt.Fprintf(stderr, "FAIL: internal/cli test home: %v\n", err)
		return 1
	}
	return run()
}

func setTestHome(home string) error {
	path := filepath.Join(home, filepath.FromSlash(userConfig))
	if err := os.Mkdir(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(testHomeModel), 0o600); err != nil {
		return err
	}
	for _, v := range []string{"HOME", "USERPROFILE", "AppData", "LocalAppData"} {
		if err := os.Setenv(v, home); err != nil {
			return err
		}
	}
	// Unset, both follow HOME, also when a test moves HOME again.
	for _, v := range []string{"XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		if err := os.Unsetenv(v); err != nil {
			return err
		}
	}
	return nil
}

// refuseLeakedState fails the run when a test left run state in the source
// tree instead of a temporary directory (#777).
func refuseLeakedState(code int, stderr io.Writer) int {
	if _, err := os.Lstat(stateDir); err != nil {
		return code
	}
	fmt.Fprintf(stderr, "FAIL: internal/cli/%s exists: a test ran creep without t.Chdir(t.TempDir()); remove it and rerun\n", stateDir)
	return max(code, 1)
}

// Protection (#783): a test that scans with the user config TestMain left it
// leaves run state behind, and that fails the run whatever the tests
// returned. The scan runs in a temporary directory, so this test leaks none.
func TestLeakedStateFailsWithoutUserModel(t *testing.T) {
	t.Chdir(t.TempDir())
	var stderr strings.Builder
	if code := refuseLeakedState(0, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("clean directory: code %d, stderr %q", code, stderr.String())
	}
	_, _, scanErr := run("scan", ".")
	for code, want := range map[int]int{0: 1, 2: 2} {
		stderr.Reset()
		if got := refuseLeakedState(code, &stderr); got != want || !strings.Contains(stderr.String(), stateDir+" exists") {
			t.Errorf("tests exit %d: code %d, stderr %q; want %d naming %s\nscan: %s", code, got, stderr.String(), want, stateDir, scanErr)
		}
	}
}

func TestWithTestHome(t *testing.T) {
	// withTestHome sets the process environment; t.Setenv restores it.
	for _, v := range []string{"HOME", "USERPROFILE", "AppData", "LocalAppData", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		t.Setenv(v, t.TempDir())
	}
	tmp := t.TempDir()
	setTemp := func(dir string) {
		for _, v := range []string{"TMPDIR", "TMP", "TEMP"} {
			t.Setenv(v, dir)
		}
	}

	setTemp(tmp)
	var stderr strings.Builder
	code := withTestHome(&stderr, func() int {
		for name, dir := range map[string]func() (string, error){"home": os.UserHomeDir, "config": os.UserConfigDir, "cache": os.UserCacheDir} {
			if got, err := dir(); err != nil || !strings.HasPrefix(got, tmp+string(filepath.Separator)) {
				t.Errorf("user %s directory %q (%v), want it under %s", name, got, err, tmp)
			}
		}
		return 7
	})
	if code != 7 || stderr.Len() != 0 {
		t.Errorf("code %d, stderr %q; want the tests' 7 and none", code, stderr.String())
	}
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Errorf("left %v in the temporary directory (%v)", left, err)
	}

	setTemp(filepath.Join(tmp, "missing"))
	code = withTestHome(&stderr, func() int { t.Error("the tests ran with the real home"); return 0 })
	if code != 1 || !strings.Contains(stderr.String(), "FAIL: internal/cli test home") {
		t.Errorf("no temporary directory: code %d, stderr %q; want 1 and a FAIL line", code, stderr.String())
	}
}
