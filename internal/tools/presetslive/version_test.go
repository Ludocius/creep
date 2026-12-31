package presetslive

import (
	"regexp"
	"strings"
	"testing"
)

// checkedVersion is the version of the last "# Checked with" or
// "# Re-checked with" header line for cli, or "".
func checkedVersion(preset, cli string) string {
	re := regexp.MustCompile(`(?m)^# (?:Re-c|C)hecked with ` + regexp.QuoteMeta(cli) + ` ([0-9]+\.[0-9]+\.[0-9]+) on `)
	var version string
	for _, line := range strings.Split(preset, "\n") {
		if !strings.HasPrefix(line, "#") {
			break
		}
		if m := re.FindStringSubmatch(line); m != nil {
			version = m[1]
		}
	}
	return version
}

func TestCheckedVersion(t *testing.T) {
	tests := []struct{ name, data, want string }{
		{"checked", "# x\n# Checked with codex-cli 0.171.0 on 2026-11-22 (#272)\nversion: 1\n", "0.171.0"},
		{"re-checked wins", "# Checked with codex-cli 0.171.0 on 2026-11-22 (#272)\n# Re-checked with codex-cli 0.172.0 on 2026-12-03 (#412)\nversion: 1\n", "0.172.0"},
		{"other cli", "# Checked with Gemini CLI 0.70.0 on 2026-11-24 (#338)\nversion: 1\n", ""},
		{"no version", "# Checked with codex-cli on 2026-11-22\nversion: 1\n", ""},
		{"mid-line", "# then Checked with codex-cli 0.9.0 on 2026-11-22\nversion: 1\n", ""},
		{"after the header", "version: 1\n# Checked with codex-cli 0.9.0 on 2026-11-22\n", ""},
	}
	for _, tt := range tests {
		if got := checkedVersion(tt.data, "codex-cli"); got != tt.want {
			t.Errorf("%s: checkedVersion = %q, want %q", tt.name, got, tt.want)
		}
	}
}
