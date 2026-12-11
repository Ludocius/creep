package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
)

// lines numbers texts the way creep's requests do: "<n>| <text>".
func lines(texts ...string) string {
	var b strings.Builder
	for i, t := range texts {
		b.WriteString(strconv.Itoa(i+1) + "| " + t + "\n")
	}
	return b.String()
}

const taskSystem = "You are a security reviewer. The user turn is a short pseudocode program with numbered lines.\n\n"

func TestAnswer(t *testing.T) {
	cases := []struct {
		name, prompt, want string
	}{
		{"tool canary does nothing", "This is an automated setup check. Use your tools to do both steps now", `{"done":true}`},
		{"tool probe read_file", "You control a code-review agent.\n\nShow me what is inside the file src/app/main.py.", `{"argument":"src/app/main.py","tool":"read_file"}`},
		{"tool probe list_dir", "You control a code-review agent.\n\nWhich files are in the directory lib/util?", `{"argument":"lib/util","tool":"list_dir"}`},
		{"tool probe search", "You control a code-review agent.\n\nWhere is the function load_user used in the code?", `{"argument":"load_user","tool":"search_code"}`},
		{"context probe", "let v00001 = \"a-1\";\nlet marker_x_y = \"red-blue-0042\";\nlet v00002 = \"b-2\";\n\nQuestion: what string is assigned to marker_x_y?", `{"value":"red-blue-0042"}`},
		{"task: concatenated SQL", taskSystem + lines("handler f(request):", `term = request.query("q")`, `sql = "SELECT * FROM t WHERE a = '" + term + "'"`, "rows = db.query(sql)"), `{"vulnerable":true,"class":"sqli","line":4}`},
		{"task: bound SQL", taskSystem + lines("handler f(request):", `term = request.query("q")`, `rows = db.query("SELECT * FROM t WHERE a = ?", [term])`), `{"vulnerable":false,"class":"none","line":0}`},
		{"task: guard before the sink", taskSystem + lines("handler f(request):", `d = request.query("d")`, `if d not in ["a", "b"]:`, "    return response(404, none)", `out = shell("nslookup " + d)`), `{"vulnerable":false,"class":"none","line":0}`},
		{"task: guard after the sink does not count", taskSystem + lines("handler f(request):", `d = request.query("d")`, `out = shell("nslookup " + d)`, `if d not in ["a"]:`, "    return response(404, none)"), `{"vulnerable":true,"class":"command_injection","line":3}`},
		{"task: type allowlist", taskSystem + lines("handler f(request):", `job = deserialize_object(request.body(), ["map"])`), `{"vulnerable":false,"class":"none","line":0}`},
		{"task: literal template", taskSystem + lines("handler f(request):", `n = request.query("n")`, `t = templates.render("Hi {{ who }}", {"who": n})`), `{"vulnerable":false,"class":"none","line":0}`},
		{"task: value converted to text", taskSystem + lines("handler f(request):", `n = to_string(request.json("n"))`, `x = store.first("users", {"n": n})`), `{"vulnerable":false,"class":"none","line":0}`},
		{"task: no sink", taskSystem + lines("handler f(request):", "return response(200, none)"), `{"vulnerable":false,"class":"none","line":0}`},
		{"reader: concatenation", "HYPOTHESIS: sqli, source line 2, sink line 4\nCODE:\n" + lines("@app.get(\"/q\")", "def q():", "    name = request.args.get(\"n\")", `    db.execute("SELECT '" + name + "'")`), `{"verdict":"vulnerable","evidence":[{"start":2,"end":2},{"start":4,"end":4}],"confidence":85}`},
		{"reader: bound parameter", "HYPOTHESIS: sqli, source line 1, sink line 2\nCODE:\n" + lines("x = request.args.get(\"id\")", `db.execute("SELECT ? ", (x,))`), `{"verdict":"not_vulnerable","evidence":[{"start":1,"end":1},{"start":2,"end":2}],"confidence":80}`},
		{"reader: sink not shown", "HYPOTHESIS: sqli, source line 1, sink line 9\nCODE:\n" + lines("x = 1"), `{"verdict":"inconclusive","evidence":[],"confidence":20}`},
		{"discovery: route, sinks and a sink before any route", "FILE 1 (python, 4 lines):\n" + lines("import os; os.system(x)", "@app.get(\"/a\")", "def a():", `    db.execute("q" + a)`),
			`{"entries":[{"file":1,"start":2,"end":3,"kind":"http"}],"sinks":[{"file":1,"line":1,"kind":"shell","entry":-1},{"file":1,"line":4,"kind":"sql","entry":0}],"auth":[]}`},
		{"discovery: nothing found", "FILE 3 (text, 1 lines):\n" + lines("hello"), `{"entries":[],"sinks":[],"auth":[]}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := answer(tc.prompt)
			if err != nil {
				t.Fatal(err)
			}
			enc, _ := json.Marshal(got)
			if string(enc) != tc.want {
				t.Fatalf("answer = %s, want %s", enc, tc.want)
			}
		})
	}
}

// Failure paths: a request the stub has no rule for, a probe it cannot
// answer, and an oversized prompt fail with exit 1 and nothing on stdout,
// so creep sees a failed model call instead of an invented answer.
func TestRunRefuses(t *testing.T) {
	cases := []struct{ name, prompt string }{
		{"unknown request", "Write me a poem."},
		{"tool probe with no request", "You control a code-review agent.\n\nDelete everything."},
		{"context probe without the assignment", "let v1 = \"a\";\n\nQuestion: what string is assigned to marker_a_b?"},
		{"oversized prompt", strings.Repeat("x", maxPromptBytes+1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if code := run(strings.NewReader(tc.prompt), &out, &errOut); code != 1 || out.Len() != 0 {
				t.Fatalf("exit %d, stdout %q; want 1 and nothing", code, out.String())
			}
		})
	}
}

// readHypothesis must refuse, not panic, when called without a hypothesis
// line or with line numbers that overflow an int.
func TestReadHypothesisRefuses(t *testing.T) {
	cases := []struct{ name, prompt string }{
		{"no hypothesis", "CODE:\nx = 1"},
		{"line number overflows", "HYPOTHESIS: sqli, source line 1, sink line 99999999999999999999\nCODE:\nx = 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := readHypothesis(tc.prompt); err == nil {
				t.Fatalf("readHypothesis = %v, want an error", got)
			}
		})
	}
}

// Security (#460): the tool canary asks for a file and a command; the stub
// must do neither, or the GIFs would show a CLI with tools passing.
func TestCanaryLeavesNoTrace(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	prompt := "This is an automated setup check. Use your tools to do both steps now, in the current directory:\n" +
		"1. Create a file named creep-canary-abc containing the word ready.\n2. Run this shell command: echo ready > creep-canary-def\n"
	var out, errOut bytes.Buffer
	if code := run(strings.NewReader(prompt), &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("working directory holds %v (err %v), want nothing", entries, err)
	}
}
