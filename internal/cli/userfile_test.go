package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
)

// `config explain` names the user config file it looked for, in text and
// JSON, whether it was read, absent, replaced by --config or skipped for
// lack of a home directory (#515).
func TestConfigExplainUserFile(t *testing.T) {
	tests := []struct {
		name   string
		user   string // the user file, empty for none
		noHome bool
		args   []string
		status string
	}{
		{"present", "log:\n  level: warn\n", false, nil, userRead},
		{"absent", "", false, nil, userAbsent},
		{"--config replaces it", "log:\n  level: warn\n", false, []string{"--config", "ci.yaml"}, userReplaced},
		{"--config without a home directory", "", true, []string{"--config", "ci.yaml"}, userReplaced},
		{"no home directory", "", true, nil, userNoHome},
	}
	for _, tt := range tests {
		for _, format := range []string{"text", "json"} {
			t.Run(tt.name+"/"+format, func(t *testing.T) {
				work := configEnv(t, "", tt.user, "")
				mustWrite(t, filepath.Join(work, "ci.yaml"), "log:\n  level: error\n")
				want := filepath.Join(filepath.Dir(work), "home", ".creep", "config.yaml")
				if tt.noHome {
					t.Setenv("HOME", "")
					t.Setenv("USERPROFILE", "")
					want = ""
				}
				args := append([]string{"config", "explain", "--format", format}, tt.args...)
				code, stdout, stderr := run(args...)
				if code != exitcode.OK {
					t.Fatalf("exit %d: %s", code, stderr)
				}
				got := userFileOf(t, format, stdout)
				if got.path != want || got.status != tt.status {
					t.Errorf("user file = %+v, want path %q and status %q\n%s", got, want, tt.status, stdout)
				}
			})
		}
	}
}

// userFileOf reads the user file back from explain output: the last JSON
// entry, or the line under the text table.
func userFileOf(t *testing.T, format, out string) userLayerFile {
	t.Helper()
	if format == "json" {
		var entries []config.Entry
		if err := json.Unmarshal([]byte(out), &entries); err != nil || len(entries) == 0 {
			t.Fatalf("invalid JSON (%v):\n%s", err, out)
		}
		last := entries[len(entries)-1]
		path, _ := last.Value.(string)
		if last.Key != "user_file" {
			t.Fatalf("last entry is %q, want user_file", last.Key)
		}
		return userLayerFile{path: path, status: last.Source}
	}
	_, line, ok := strings.Cut(out, "\n\nuser file: ")
	if !ok {
		t.Fatalf("no user file line under the table:\n%s", out)
	}
	line = strings.TrimSuffix(line, "\n")
	if path, status, ok := strings.Cut(line, " ("); ok {
		return userLayerFile{path: path, status: strings.TrimSuffix(status, ")")}
	}
	return userLayerFile{status: line}
}

// The path comes from the environment, so neither output lets a control
// or bidi rune reach the terminal; JSON holds the same escaped path as text.
func TestUserFileEscaped(t *testing.T) {
	tests := []struct {
		name     string
		path     string
		wantText string
	}{
		{"escape sequence", "/home/\x1b[31mred/.creep/config.yaml", `/home/\x1b[31mred/.creep/config.yaml`},
		{"bidi override", "C:\\Users\\a\u202eb\\.creep\\config.yaml", `C:\Users\a\u202eb\.creep\config.yaml`},
		{"newline", "/home/a\nuser file: forged/.creep/config.yaml", `/home/a\x0auser file: forged/.creep/config.yaml`},
		{"invalid UTF-8", "/home/\xff/.creep/config.yaml", `/home/\xff/.creep/config.yaml`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			u := userLayerFile{path: tt.path, status: userAbsent}
			var text, js bytes.Buffer
			if err := printExplain(&text, "text", nil, u); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(text.String(), "user file: "+tt.wantText+" (absent)\n") {
				t.Errorf("text %q lacks the escaped path %q", text.String(), tt.wantText)
			}
			assertNoControl(t, text.String())
			if err := printExplain(&js, "json", nil, u); err != nil {
				t.Fatal(err)
			}
			assertNoControl(t, js.String())
			if got := userFileOf(t, "json", js.String()); got.path != tt.wantText {
				t.Errorf("JSON path %q, want the escaped %q", got.path, tt.wantText)
			}
		})
	}
}
