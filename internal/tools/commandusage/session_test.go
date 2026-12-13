package main

import (
	"strings"
	"testing"
)

// Records in the Gemini CLI 0.70.0 shape (chatRecordingService, JSONL).
const (
	meta    = `{"sessionId":"abcd1234-0000","projectHash":"ph","startTime":"2026-12-13T10:00:00Z","lastUpdated":"2026-12-13T10:00:00Z","kind":"main"}`
	ctxTurn = `{"id":"c0","timestamp":"t","type":"user","content":[{"text":"<session_context>\nThis is the Gemini CLI. OS: linux\n</session_context>"}]}`
	user1   = `{"id":"u1","timestamp":"t","type":"user","content":[{"text":"abcd"}]}`
	user2   = `{"id":"u2","timestamp":"t","type":"user","content":"efghij"}`
	tok     = `"tokens":{"input":9000,"output":40,"cached":8000,"thoughts":300,"tool":5,"total":9345}`
	gem1    = `{"id":"g1","timestamp":"t","type":"gemini","content":"xy","thoughts":[],` + tok + `,"model":"gemini-3.5-pro"}`
	gem2    = `{"id":"g2","timestamp":"t","type":"gemini","content":"zzz",` + tok + `,"model":"gemini-3.5-pro"}`
	setLast = `{"$set":{"lastUpdated":"t"}}`
)

func jsonl(lines ...string) string { return strings.Join(lines, "\n") + "\n" }

func TestParseSession(t *testing.T) {
	one := sample{"gemini-3.5-pro", "2026-12-13", 4, 2, 9005, 340}
	two := sample{"gemini-3.5-pro", "2026-12-13", 4, 5, 18010, 680}
	tests := []struct {
		name    string
		data    string
		want    sample
		ok      bool
		wantErr string
	}{
		{"0.70.0 session, context turn is not what creep sent", jsonl(meta, ctxTurn, setLast, user1, setLast, gem1, setLast), one, true, ""},
		{"hook context is the CLI's too", jsonl(meta, `{"id":"h","type":"user","content":"  <hook_context>x</hook_context>"}`, user1, gem1), one, true, ""},
		{"two internal turns are both billed", jsonl(meta, user1, gem1, gem2), two, true, ""},
		{"only the first prompt turn is what was sent", jsonl(meta, user1, user2, gem1), one, true, ""},
		{"a re-pushed id counts once, its last record", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"",`+tok+`}`, gem1), one, true, ""},
		{"rewind drops the turn and every later one", jsonl(meta, user1, gem1, user2, gem2, `{"$rewindTo":"u2"}`), one, true, ""},
		{"rewind to an unknown id drops everything", jsonl(meta, user1, gem1, `{"$rewindTo":"nope"}`), sample{}, false, ""},
		{"patch removeIds drops a turn", jsonl(meta, user1, gem1, gem2, `{"$patch":{"removeIds":["g2"]}}`), one, true, ""},
		{"patch content replaces a turn's text", jsonl(meta, user2, gem1, `{"$patch":{"id":"u2","content":[{"text":"abcd"}]}}`), one, true, ""},
		{"patch updates replace several", jsonl(meta, user2, gem2, `{"$patch":{"updates":[{"id":"u2","content":"abcd"},{"id":"g2","content":"xy"}]}}`),
			sample{"gemini-3.5-pro", "2026-12-13", 4, 2, 9005, 340}, true, ""},
		{"a removed id pushed again counts", jsonl(meta, user1, gem1, `{"$patch":{"removeIds":["g1"]}}`, gem1), one, true, ""},
		{"$set messages replaces the conversation", jsonl(meta, user2, gem2, `{"$set":{"messages":[`+user1+`,`+gem1+`]}}`), one, true, ""},
		{"$set startTime moves the day", jsonl(meta, user1, gem1, `{"$set":{"startTime":"2026-12-14T01:00:00+02:00"}}`), one, true, ""},
		{"a torn line is skipped as the CLI skips it", jsonl(meta, user1, gem1, `{"id":"g2","type":"gem`), one, true, ""},
		{"legacy .json, one object", `{"sessionId":"s","projectHash":"ph","startTime":"2026-12-13T10:00:00Z","messages":[` + user1 + `,` + gem1 + `]}`, one, true, ""},
		{"legacy .json pretty-printed", "{\n \"sessionId\": \"s\",\n \"projectHash\": \"ph\",\n \"startTime\": \"2026-12-13T10:00:00Z\",\n \"messages\": [\n  " + user1 + ",\n  " + gem1 + "\n ]\n}\n", one, true, ""},
		{"no billed turn is not a sample", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"x","tokens":null}`), sample{}, false, ""},
		{"only the context turn is not a sample", jsonl(meta, ctxTurn, gem1), sample{}, false, ""},
		{"start time that is not a time is dropped", jsonl(`{"sessionId":"s","projectHash":"ph","startTime":"AKIA secret"}`, user1, gem1),
			sample{"gemini-3.5-pro", "", 4, 2, 9005, 340}, true, ""},
		{"hostile model name is not copied", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"xy","model":"AKIA,secret\n",`+tok+`}`),
			sample{"unknown", "2026-12-13", 4, 2, 9005, 340}, true, ""},
		{"renamed token fields are refused, not read as zero", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"x","tokens":{"promptTokenCount":9000}}`), sample{}, false, "no input count"},
		{"zero input refused", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"x","tokens":{"input":0,"output":5}}`), sample{}, false, "no input count"},
		{"negative count refused", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"x","tokens":{"input":-1}}`), sample{}, false, "out of range"},
		{"huge count refused", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"x","tokens":{"input":1,"output":268435457}}`), sample{}, false, "out of range"},
		{"a count as a string is refused, not skipped", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"x","tokens":{"input":"9000"}}`), sample{}, false, "wrong type"},
		{"a fractional count is refused", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"x","tokens":{"input":1.5}}`), sample{}, false, "wrong type"},
		{"a count past int is refused", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"x","tokens":{"input":1e30}}`), sample{}, false, "wrong type"},
		{"an id of the wrong type is refused", jsonl(meta, `{"id":5,"type":"user","content":"x"}`, user1, gem1), sample{}, false, "wrong type"},
		{"a legacy file of the wrong shape is refused", `{"sessionId":"s","projectHash":"ph","messages":[{"id":"g","type":"gemini","tokens":{"input":"1"}}]}`, sample{}, false, "not a Gemini CLI session"},
		{"a case-variant input key is not read", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"x","tokens":{"INPUT":9000,"output":5}}`), sample{}, false, "no input count"},
		{"a case-variant output key is not read", jsonl(meta, user1, `{"id":"g1","type":"gemini","content":"xy","model":"m","tokens":{"input":9000,"Output":999,"thoughts":7}}`),
			sample{"m", "2026-12-13", 4, 2, 9000, 7}, true, ""},
		{"content of the wrong shape", jsonl(meta, `{"id":"u1","type":"user","content":42}`), sample{}, false, "neither text nor parts"},
		{"no record at all", "secret-text\nmore", sample{}, false, "not a Gemini CLI session"},
		{"a line past the bound", jsonl(meta, `{"id":"u1","type":"user","content":"`+strings.Repeat("a", maxLineBytes)+`"}`), sample{}, false, "record past"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, ok, err := parseSession([]byte(tt.data))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if ok != tt.ok || (ok && got != tt.want) {
				t.Fatalf("got %+v ok=%v, want %+v ok=%v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestParseSessionID(t *testing.T) {
	if _, id, _, err := parseSession([]byte(jsonl(meta, user1, gem1))); err != nil || id != "abcd1234-0000" {
		t.Fatalf("id %q, err %v", id, err)
	}
}

// A session's sum stays bounded however many turns a planted record holds.
func TestBillStaysBounded(t *testing.T) {
	var s sample
	big := &tokens{Input: maxTurnTokens, Output: maxTurnTokens}
	var err error
	for range 4 {
		if err = s.bill(big); err != nil {
			break
		}
	}
	if err == nil || s.billedIn > maxTurnTokens || s.billedOut > maxTurnTokens {
		t.Fatalf("billed %d with err %v, want a refusal before overflow", s.billedIn, err)
	}
	if err := s.addBill(1, 0); err == nil {
		t.Fatal("a subagent bill past the bound was added")
	}
}

func TestModelName(t *testing.T) {
	tests := []struct{ in, want string }{
		{"gemini-3.5-flash", "gemini-3.5-flash"},
		{"", "unknown"},
		{"Gemini", "unknown"},
		{"a,b", "unknown"},
		{"a\"b", "unknown"},
		{strings.Repeat("a", 65), "unknown"},
		{strings.Repeat("a", 64), strings.Repeat("a", 64)},
	}
	for _, tt := range tests {
		if got := modelName(tt.in); got != tt.want {
			t.Errorf("modelName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestSanitizeID(t *testing.T) {
	tests := []struct{ in, want string }{
		{"abcd1234-0000_X", "abcd1234-0000_X"},
		{"../etc", "___etc"},
		{`a/b\c`, "a_b_c"},
		{"é", "_"},
		{"😀", "__"}, // two UTF-16 units, as JavaScript counts
		{"", ""},
	}
	for _, tt := range tests {
		if got := sanitizeID(tt.in); got != tt.want {
			t.Errorf("sanitizeID(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
