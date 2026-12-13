package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// promptText stands for prompt text a session holds; it must never reach
// the CSV or an error.
const promptText = "creep-prompt-text-marker-0123456789"

const cli = "0.70.0"

// session is a 0.70.0 main session: metadata, the CLI's context turn, the
// prompt and one billed answer.
func session(id, start, prompt, reply string) string {
	return jsonl(`{"sessionId":"`+id+`","projectHash":"ph","startTime":"`+start+`","kind":"main"}`,
		ctxTurn,
		`{"id":"u1","type":"user","content":[{"text":"`+prompt+`"}]}`, setLast,
		`{"id":"g1","type":"gemini","content":"`+reply+`",`+tok+`,"model":"gemini-3.5-pro"}`)
}

// subagent is a subagent conversation billed 100 in and 10 out.
const subagent = `{"sessionId":"sub","projectHash":"ph","kind":"subagent"}
{"id":"s1","type":"user","content":"task"}
{"id":"s2","type":"gemini","content":"done","tokens":{"input":100,"output":10}}
`

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

const d1, d2 = "2026-12-01T09:00:00Z", "2026-12-02T09:00:00Z"

func TestRun(t *testing.T) {
	chats := func(home string) string { return filepath.Join(home, ".gemini", "tmp", "proj", "chats") }
	main1 := func(t *testing.T, h string) {
		write(t, filepath.Join(chats(h), "session-2026-12-01T09-00-aaaa0001.jsonl"), session("aaaa0001-x", d1, "abcd", "xy"))
	}
	tests := []struct {
		name     string
		setup    func(t *testing.T, home string)
		home     func(home string) string
		cli      string
		wantCode int
		wantOut  string
		wantErr  string
	}{
		{"rows in lexical order, numbers only, dates in the header", func(t *testing.T, h string) {
			write(t, filepath.Join(chats(h), "session-2026-12-02T09-00-bbbb0002.jsonl"), session("bbbb0002", d2, promptText, "ok"))
			main1(t, h)
		}, nil, cli, 0, "# Gemini CLI's session records under GEMINI_CLI_HOME (Gemini CLI 0.70.0,\n# 2026-12-01 to 2026-12-02,|gemini-3.5-pro,4,2,9005,340\ngemini-3.5-pro,35,2,9005,340\n", ""},
		{"subagent bills join their session", func(t *testing.T, h string) {
			main1(t, h)
			write(t, filepath.Join(chats(h), "aaaa0001-x", "sub-1.jsonl"), subagent)
			write(t, filepath.Join(chats(h), "aaaa0001-x", "sub-2.jsonl"), subagent)
		}, nil, cli, 0, "gemini-3.5-pro,4,2,9205,360\n", ""},
		{"subagents of no session fail", func(t *testing.T, h string) {
			main1(t, h)
			write(t, filepath.Join(chats(h), "zzzz9999", "sub-1.jsonl"), subagent)
		}, nil, cli, 2, "", "1 subagent directories match no session"},
		{"a legacy .json the CLI rewrote is read once", func(t *testing.T, h string) {
			main1(t, h)
			write(t, filepath.Join(chats(h), "session-2026-12-01T09-00-aaaa0001.json"),
				`{"sessionId":"aaaa0001-x","projectHash":"ph","messages":[`+user1+`,`+gem1+`]}`)
		}, nil, cli, 0, "gemini-3.5-pro,4,2,9005,340\n", ""},
		{"a legacy .json alone is read", func(t *testing.T, h string) {
			write(t, filepath.Join(chats(h), "session-old.json"),
				`{"sessionId":"s","projectHash":"ph","startTime":"`+d1+`","messages":[`+user1+`,`+gem1+`]}`)
		}, nil, cli, 0, "gemini-3.5-pro,4,2,9005,340\n", ""},
		{"files outside the session layout are not read", func(t *testing.T, h string) {
			main1(t, h)
			write(t, filepath.Join(chats(h), "notes.jsonl"), "not json "+promptText)
			write(t, filepath.Join(h, ".gemini", "tmp", "proj", "session-9.jsonl"), "not json "+promptText)
			write(t, filepath.Join(chats(h), "aaaa0001-x", "deeper", "x.jsonl"), "not json "+promptText)
			write(t, filepath.Join(h, ".gemini", "settings.json"), "{}")
		}, nil, cli, 0, "gemini-3.5-pro,4,2,9005,340\n", ""},
		{"a session with no billed turn is skipped", func(t *testing.T, h string) {
			main1(t, h)
			write(t, filepath.Join(chats(h), "session-x.jsonl"), jsonl(meta, `{"id":"u","type":"user","content":"`+promptText+`"}`))
		}, nil, cli, 0, "gemini-3.5-pro,4,2,9005,340\n", ""},
		{"an oversized session fails, its bill is not lost unseen", func(t *testing.T, h string) {
			main1(t, h)
			write(t, filepath.Join(chats(h), "session-z.jsonl"), strings.Repeat("x", maxFileBytes+1))
		}, nil, cli, 2, "", "larger than 33554432 bytes"},
		{"an oversized subagent fails, its bill is not lost unseen", func(t *testing.T, h string) {
			main1(t, h)
			write(t, filepath.Join(chats(h), "aaaa0001-x", "sub-1.jsonl"), subagent+strings.Repeat(" ", maxFileBytes))
		}, nil, cli, 2, "", "larger than 33554432 bytes"},
		{"the header says what is not counted", main1, nil, cli, 0, "(checkNextSpeaker and similar)|gemini-3.5-pro,4,2,9005,340\n", ""},
		{"no session day gives unknown dates", func(t *testing.T, h string) {
			write(t, filepath.Join(chats(h), "session-1.jsonl"), jsonl(`{"sessionId":"s","projectHash":"ph"}`, user1, gem1))
		}, nil, cli, 0, "# unknown to unknown,|gemini-3.5-pro,4,2,9005,340\n", ""},
		{"a malformed session fails without quoting it", func(t *testing.T, h string) {
			write(t, filepath.Join(chats(h), "session-1.jsonl"), "{"+promptText+"\nalso not json")
		}, nil, cli, 2, "", "not a Gemini CLI session record"},
		{"no session fails", func(t *testing.T, h string) {
			write(t, filepath.Join(chats(h), "x.txt"), "x")
		}, nil, cli, 2, "", "no billed session found"},
		{"a missing home tree fails", func(*testing.T, string) {}, nil, cli, 2, "", "read"},
		{"no -home fails", func(*testing.T, string) {}, func(string) string { return "" }, cli, 2, "", "-home is required"},
		{"no -cli fails", main1, nil, "", 2, "", "-cli must be"},
		{"a -cli with a comma or newline fails", main1, nil, "0.70,\n#x", 2, "", "-cli must be"},
		{"a -cli past 32 bytes fails", main1, nil, strings.Repeat("1", 33), 2, "", "-cli must be"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			tt.setup(t, home)
			if tt.home != nil {
				home = tt.home(home)
			}
			var stdout, stderr bytes.Buffer
			code := run(home, tt.cli, "", &stdout, &stderr)
			if code != tt.wantCode {
				t.Fatalf("exit %d, want %d; stderr %q", code, tt.wantCode, stderr.String())
			}
			if strings.Contains(stdout.String()+stderr.String(), promptText) {
				t.Fatal("session text reached the output")
			}
			if !strings.Contains(stderr.String(), tt.wantErr) {
				t.Fatalf("stderr %q, want %q", stderr.String(), tt.wantErr)
			}
			if tt.wantCode == 0 {
				checkCSV(t, stdout.String(), tt.wantOut)
			}
		})
	}
}

// checkCSV checks the rows after the column line and, when want holds
// "head|rows", that the header holds head.
func checkCSV(t *testing.T, got, want string) {
	t.Helper()
	head, rows, split := strings.Cut(want, "|")
	if !split {
		head, rows = "", want
	}
	const columns = "model,stdin_bytes,stdout_bytes,billed_input,billed_output\n"
	if !strings.Contains(got, head) || !strings.HasSuffix(got, columns+rows) {
		t.Fatalf("csv\n%s\nwant header with %q and rows\n%s", got, head, rows)
	}
}

// A link is never followed, so a planted link cannot make the tool read a
// file outside the CLI home.
func TestRunSkipsLinks(t *testing.T) {
	home, outside := t.TempDir(), t.TempDir()
	chats := filepath.Join(home, ".gemini", "tmp", "proj", "chats")
	write(t, filepath.Join(chats, "session-1.jsonl"), session("aaaa0001", d1, "abcd", "xy"))
	write(t, filepath.Join(outside, "session-2.jsonl"), session("bbbb", d1, "abc", "def"))
	write(t, filepath.Join(outside, "sub.jsonl"), subagent)
	if err := os.Symlink(filepath.Join(outside, "session-2.jsonl"), filepath.Join(chats, "session-2.jsonl")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	for _, link := range []string{filepath.Join(home, ".gemini", "tmp", "linked"), filepath.Join(chats, "aaaa0001")} {
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run(home, cli, "", &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	checkCSV(t, stdout.String(), "gemini-3.5-pro,4,2,9005,340\n")
}

func TestRunWritesOut(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(home, ".gemini", "tmp", "p", "chats", "session-1.jsonl"), session("a", d1, "abcd", "xy"))
	out := filepath.Join(t.TempDir(), "gemini.csv")
	var stdout, stderr bytes.Buffer
	if code := run(home, cli, out, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	got, err := os.ReadFile(out)
	if err != nil || stdout.Len() != 0 {
		t.Fatalf("read %v, stdout %q", err, stdout.String())
	}
	checkCSV(t, string(got), "Gemini CLI 0.70.0,\n# 2026-12-01 to 2026-12-01,|gemini-3.5-pro,4,2,9005,340\n")
	if code := run(home, cli, filepath.Join(out, "missing", "x.csv"), &stdout, &stderr); code != 2 {
		t.Fatalf("unwritable out: exit %d, want 2", code)
	}
}
