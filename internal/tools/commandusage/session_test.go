package main

import (
	"strings"
	"testing"
)

func TestParseSession(t *testing.T) {
	const tok = `"tokens":{"input":9000,"output":40,"cached":8000,"thoughts":300,"tool":5,"total":9345}`
	tests := []struct {
		name    string
		data    string
		want    sample
		ok      bool
		wantErr string
	}{
		{"one turn, string content", `{"messages":[{"type":"user","content":"abcd"},{"type":"gemini","content":"xy","model":"gemini-3.5-pro",` + tok + `}]}`,
			sample{"gemini-3.5-pro", 4, 2, 9005, 340}, true, ""},
		{"parts content counts only text", `{"messages":[{"type":"user","content":[{"text":"ab"},{"inlineData":{"data":"AAAA"}},{"text":"c"}]},{"type":"gemini","content":[{"text":"xyz"}],"model":"m",` + tok + `}]}`,
			sample{"m", 3, 3, 9005, 340}, true, ""},
		{"two internal turns are both billed", `{"messages":[{"type":"user","content":"a"},{"type":"gemini","content":"x","model":"m",` + tok + `},{"type":"gemini","content":"y",` + tok + `}]}`,
			sample{"m", 1, 2, 18010, 680}, true, ""},
		{"only the first user turn is what was sent", `{"messages":[{"type":"user","content":"abc"},{"type":"user","content":"defgh"},{"type":"gemini","content":"","model":"m",` + tok + `}]}`,
			sample{"m", 3, 0, 9005, 340}, true, ""},
		{"info and error turns are ignored", `{"messages":[{"type":"info","content":"hello"},{"type":"user","content":"a"},{"type":"error","content":"oops"},{"type":"gemini","content":"x","model":"m",` + tok + `}]}`,
			sample{"m", 1, 1, 9005, 340}, true, ""},
		{"no billed turn is not a sample", `{"messages":[{"type":"user","content":"a"},{"type":"gemini","content":"x","tokens":null}]}`, sample{}, false, ""},
		{"no user turn is not a sample", `{"messages":[{"type":"gemini","content":"x","model":"m",` + tok + `}]}`, sample{}, false, ""},
		{"empty session", `{"messages":[]}`, sample{}, false, ""},
		{"hostile model name is not copied", `{"messages":[{"type":"user","content":"a"},{"type":"gemini","content":"x","model":"AKIA,secret\n",` + tok + `}]}`,
			sample{"unknown", 1, 1, 9005, 340}, true, ""},
		{"missing model name", `{"messages":[{"type":"user","content":"a"},{"type":"gemini","content":"x",` + tok + `}]}`,
			sample{"unknown", 1, 1, 9005, 340}, true, ""},
		{"negative count refused", `{"messages":[{"type":"user","content":"a"},{"type":"gemini","content":"x","tokens":{"input":-1}}]}`, sample{}, false, "out of range"},
		{"huge count refused", `{"messages":[{"type":"user","content":"a"},{"type":"gemini","content":"x","tokens":{"output":268435457}}]}`, sample{}, false, "out of range"},
		{"count past int refused", `{"messages":[{"type":"user","content":"a"},{"type":"gemini","content":"x","tokens":{"input":1e30}}]}`, sample{}, false, "not a Gemini CLI session"},
		{"not JSON", `secret-text`, sample{}, false, "not a Gemini CLI session"},
		{"content of the wrong shape", `{"messages":[{"type":"user","content":42}]}`, sample{}, false, "neither text nor parts"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok, err := parseSession([]byte(tt.data))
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
