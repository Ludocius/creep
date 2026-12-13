package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// promptText stands for prompt text a session holds; it must never reach the
// CSV or an error.
const promptText = "creep-prompt-text-marker-0123456789"

func session(user, reply string, in, out int) string {
	return `{"sessionId":"s","messages":[{"type":"user","content":"` + user + `"},` +
		`{"type":"gemini","content":"` + reply + `","model":"gemini-3.5-pro","tokens":{"input":` +
		strconv.Itoa(in) + `,"output":` + strconv.Itoa(out) + `,"cached":0,"thoughts":0,"tool":0}}]}`
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRun(t *testing.T) {
	chats := func(home string) string { return filepath.Join(home, ".gemini", "tmp", "proj", "chats") }
	tests := []struct {
		name     string
		setup    func(t *testing.T, home string)
		home     func(home string) string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{"rows in lexical order, numbers only", func(t *testing.T, h string) {
			write(t, filepath.Join(chats(h), "session-2.json"), session(promptText, "ok", 20, 3))
			write(t, filepath.Join(chats(h), "session-1.json"), session("abcd", promptText, 10, 2))
		}, nil, 0, "gemini-3.5-pro,4,35,10,2\ngemini-3.5-pro,35,2,20,3\n", ""},
		{"files outside chats/session-*.json are not read", func(t *testing.T, h string) {
			write(t, filepath.Join(chats(h), "session-1.json"), session("a", "b", 10, 2))
			write(t, filepath.Join(chats(h), "notes.json"), "not json "+promptText)
			write(t, filepath.Join(h, ".gemini", "tmp", "proj", "session-9.json"), "not json "+promptText)
			write(t, filepath.Join(h, ".gemini", "settings.json"), "{}")
		}, nil, 0, "gemini-3.5-pro,1,1,10,2\n", ""},
		{"a session with no billed turn is skipped", func(t *testing.T, h string) {
			write(t, filepath.Join(chats(h), "session-1.json"), session("a", "b", 10, 2))
			write(t, filepath.Join(chats(h), "session-2.json"), `{"messages":[{"type":"user","content":"`+promptText+`"}]}`)
		}, nil, 0, "gemini-3.5-pro,1,1,10,2\n", ""},
		{"an oversized session is skipped unread", func(t *testing.T, h string) {
			write(t, filepath.Join(chats(h), "session-1.json"), session("a", "b", 10, 2))
			write(t, filepath.Join(chats(h), "session-2.json"), strings.Repeat("x", maxFileBytes+1))
		}, nil, 0, "gemini-3.5-pro,1,1,10,2\n", ""},
		{"a malformed session fails without quoting it", func(t *testing.T, h string) {
			write(t, filepath.Join(chats(h), "session-1.json"), "{"+promptText)
		}, nil, 2, "", "not a Gemini CLI session record"},
		{"no session fails", func(t *testing.T, h string) {
			write(t, filepath.Join(h, ".gemini", "tmp", "proj", "chats", "x.txt"), "x")
		}, nil, 2, "", "no billed session found"},
		{"a missing home tree fails", func(*testing.T, string) {}, nil, 2, "", "read"},
		{"no -home fails", func(*testing.T, string) {}, func(string) string { return "" }, 2, "", "-home is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			tt.setup(t, home)
			if tt.home != nil {
				home = tt.home(home)
			}
			var stdout, stderr bytes.Buffer
			code := run(home, "", &stdout, &stderr)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d; stderr %q", code, tt.wantCode, stderr.String())
			}
			if strings.Contains(stdout.String()+stderr.String(), promptText) {
				t.Fatal("session text reached the output")
			}
			if !strings.Contains(stderr.String(), tt.wantErr) {
				t.Fatalf("stderr %q, want %q", stderr.String(), tt.wantErr)
			}
			if tt.wantCode == 0 && stdout.String() != header+tt.wantOut {
				t.Fatalf("stdout\n%s\nwant rows\n%s", stdout.String(), tt.wantOut)
			}
		})
	}
}

// A link to a session elsewhere is never followed, so a planted link cannot
// make the tool read a file outside the CLI home.
func TestRunSkipsLinks(t *testing.T) {
	home, outside := t.TempDir(), t.TempDir()
	chats := filepath.Join(home, ".gemini", "tmp", "proj", "chats")
	write(t, filepath.Join(chats, "session-1.json"), session("a", "b", 10, 2))
	write(t, filepath.Join(outside, "session-2.json"), session("abc", "def", 99, 9))
	if err := os.Symlink(filepath.Join(outside, "session-2.json"), filepath.Join(chats, "session-2.json")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(home, ".gemini", "tmp", "linked")); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run(home, "", &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if want := header + "gemini-3.5-pro,1,1,10,2\n"; stdout.String() != want {
		t.Fatalf("stdout %q, want %q", stdout.String(), want)
	}
}

func TestRunWritesOut(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".gemini", "tmp", "p", "chats", "session-1.json"), session("a", "b", 10, 2))
	out := filepath.Join(t.TempDir(), "gemini.csv")
	var stdout, stderr bytes.Buffer
	if code := run(home, out, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	got, err := os.ReadFile(out)
	if err != nil || string(got) != header+"gemini-3.5-pro,1,1,10,2\n" || stdout.Len() != 0 {
		t.Fatalf("file %q (%v), stdout %q", got, err, stdout.String())
	}
	if code := run(home, filepath.Join(out, "missing", "x.csv"), &stdout, &stderr); code != 2 {
		t.Fatalf("unwritable out: exit %d, want 2", code)
	}
}
