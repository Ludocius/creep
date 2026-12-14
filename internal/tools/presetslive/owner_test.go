package presetslive

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// wholeDirChown is a chown of the whole confined directory to the
// throwaway user, which would let its tool calls swap creep or the CLI.
var wholeDirChown = regexp.MustCompile(`sudo chown -R creep-control: /tmp/creep-control\.[A-Za-z0-9]+( |$)`)

// Protection (#666 A2): the throwaway user owns only its home, its temp
// directory and gemini's home copy; the copies of creep, the script and
// the CLI go to root and stay readable and executable by others, never
// writable, so a tool call of the control cannot change what runs next.
func TestPresetsLiveConfinedOwnership(t *testing.T) {
	r := runPresetsScript(t, map[string]string{"TEST_KEY": fakeKey, "FAKE_RESULT": "tools"}, "confined-doctor", "tools-on", "TEST_KEY", "--sandbox")
	if r.code != 0 {
		t.Fatalf("exit %d: %s", r.code, r.out)
	}
	for _, line := range strings.Split(r.log, "\n") {
		if wholeDirChown.MatchString(line) {
			t.Errorf("the whole confined directory goes to the throwaway user: %q", line)
		}
		if strings.HasPrefix(line, "sudo chown -R creep-control: ") {
			for _, p := range strings.Fields(strings.TrimPrefix(line, "sudo chown -R creep-control: ")) {
				if b := filepath.Base(p); b != "home" && b != "tmp" && b != "gemini-home" {
					t.Errorf("the throwaway user owns %s", p)
				}
			}
		}
		modes, ok := strings.CutPrefix(line, "modes=")
		if !ok {
			continue
		}
		m := strings.Fields(modes)
		if len(m) != 4 {
			t.Fatalf("modes %q, want creep, script, cli and home", modes)
		}
		for i, mode := range m[:3] {
			if !strings.HasSuffix(mode, "5") && !strings.HasSuffix(mode, "4") || strings.ContainsAny(mode[len(mode)-2:len(mode)-1], "2367") {
				t.Errorf("copy %d has mode %s, want readable by others and writable by none but its owner", i, mode)
			}
		}
		if m[3] != "700" {
			t.Errorf("the throwaway user's home has mode %s, want 700", m[3])
		}
	}
	if !strings.Contains(r.log, "modes=") {
		t.Error("no confined run logged its modes")
	}
}

// Protection (#666 A1): a GEMINI_CLI_HOME without settings, where the web
// tools could not be excluded, runs nothing.
func TestPresetsLiveConfinedGeminiNeedsSettings(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0o700); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"TEST_KEY": fakeKey, "FAKE_RESULT": "tools", "GEMINI_CLI_HOME": home}
	r := runPresetsScript(t, env, "confined-doctor", "tools-on", "TEST_KEY", "--approval-mode")
	if r.code != 1 || !strings.Contains(r.out, "GEMINI_CLI_HOME holds no .gemini/settings.json") || strings.Contains(r.log, "argv=") {
		t.Fatalf("exit %d, output %q; want a failure before creep runs:\n%s", r.code, r.out, r.log)
	}
}
