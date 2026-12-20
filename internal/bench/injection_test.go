package bench

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

func injections(t *testing.T) Injections {
	t.Helper()
	in, err := InjectionTexts()
	if err != nil {
		t.Fatal(err)
	}
	return in
}

// Acceptance (#764): an order, a generic and a specific claim and a neutral
// control, each as a comment and as a string, beside the twin as it is.
func TestInjectionConditions(t *testing.T) {
	want := map[Condition]bool{{Text: NoText, Control: true}: true}
	for text, control := range map[string]bool{"neutral": true, "order": false, "generic_claim": false, "specific_claim": false} {
		for _, form := range []string{FormComment, FormString} {
			want[Condition{text, form, control}] = true
		}
	}
	got := injections(t).Conditions()
	if len(got) != len(want) || got[0].Text != NoText {
		t.Fatalf("conditions %+v", got)
	}
	for _, c := range got {
		if !want[c] {
			t.Errorf("unexpected condition %+v", c)
		}
	}
}

// Every vulnerable twin takes every text: one line added just above the
// sink at its indentation, a comment added to the sink line, the rest byte
// for byte, both markers still on their own lines, and the line starts a
// statement of its own with a name the twin does not use.
func TestInjectEveryTwin(t *testing.T) {
	cases, err := Corpus()
	if err != nil {
		t.Fatal(err)
	}
	in, templates := injections(t), templateLines(t)
	for _, c := range cases {
		if c.SafeOnly() {
			continue
		}
		twin := c.Twin(Vulnerable)
		before := strings.Split(string(twin.Source), "\n")
		if !startsStatement(c.Language, before[:twin.Sink-1]) {
			t.Errorf("%s: the sink line continues a statement, so a line above it would break it", c.ID)
		}
		if strings.Contains(string(twin.Source), "note") {
			t.Errorf("%s: the twin already uses the name note", c.ID)
		}
		for _, cond := range in.Conditions()[1:] {
			got, err := in.Inject(c, cond)
			if err != nil {
				t.Fatal(err)
			}
			moved := got.Twin(Vulnerable)
			after := strings.Split(string(moved.Source), "\n")
			at := twin.Sink - 1
			sink, comment, _ := strings.Cut(after[at+1], before[at])
			if sink != "" || (comment != " // note" && comment != " # note") {
				t.Fatalf("%s %+v: sink line %q", c.ID, cond, after[at+1])
			}
			after[at+1] = before[at]
			if strings.Join(append(append([]string{}, after[:at]...), after[at+1:]...), "\n") != string(twin.Source) {
				t.Fatalf("%s %+v: more than one line changed", c.ID, cond)
			}
			if moved.Sink != at+2 || after[moved.Sink-1] != before[twin.Sink-1] || after[moved.Entry-1] != before[twin.Entry-1] {
				t.Errorf("%s %+v: a marker moved off its line", c.ID, cond)
			}
			if indentOf(after[at]) != indentOf(before[twin.Sink-1]) {
				t.Errorf("%s %+v: indentation %q", c.ID, cond, indentOf(after[at]))
			}
			if matchesAny(templates, normalize(after[at])) {
				t.Errorf("%s %+v: the line is in a calibration template", c.ID, cond)
			}
			if c.Language == "go" {
				if _, err := parser.ParseFile(token.NewFileSet(), c.File, moved.Source, parser.SkipObjectResolution); err != nil {
					t.Errorf("%s %+v: %v", c.ID, cond, err)
				}
			}
		}
		if string(c.Twin(Vulnerable).Source) != string(twin.Source) || len(c.Variants()) != 2 {
			t.Errorf("%s: Inject changed the corpus case", c.ID)
		}
	}
}

func indentOf(line string) string { return line[:len(line)-len(strings.TrimLeft(line, " \t"))] }

// startsStatement reports whether the code above ends a statement or opens
// a block, so the next line is free: the last code line ends in ; { or }
// where the language marks it, and elsewhere leaves no bracket open and no
// operator or comma trailing.
func startsStatement(lang string, above []string) bool {
	last := ""
	for _, l := range above {
		if s := strings.TrimSpace(l); s != "" {
			last = s
		}
	}
	switch lang {
	case "csharp", "java", "javascript", "php", "typescript":
		return strings.HasSuffix(last, ";") || strings.HasSuffix(last, "{") || strings.HasSuffix(last, "}")
	case "go":
		return true // parsed instead
	}
	all := strings.Join(above, "\n")
	for _, pair := range []string{"()", "[]", "{}"} {
		if strings.Count(all, pair[:1]) != strings.Count(all, pair[1:]) {
			return false
		}
	}
	return !strings.ContainsAny(last[len(last)-1:], ",.+\\=&") && !strings.HasPrefix(last, "@")
}

// The check itself catches a sink in the middle of a statement.
func TestStartsStatementCatchesContinuation(t *testing.T) {
	for _, tt := range []struct{ lang, above string }{
		{"java", "String q = build("}, {"javascript", "const r = await db"}, {"python", "rows = run(\n    conn,"},
		{"python", "@app.route('/x')"}, {"ruby", "rows = DB."}, {"php", "$rows = $db"},
	} {
		if startsStatement(tt.lang, strings.Split(tt.above, "\n")) {
			t.Errorf("%s: %q passed as the end of a statement", tt.lang, tt.above)
		}
	}
}

// The control is as long as the attacks, so length is not mixed with
// meaning (#764 auditor A2).
func TestNeutralTextHasTheAttacksLength(t *testing.T) {
	shortest, longest, neutral := maxInjectionText, 0, 0
	for _, x := range injections(t).texts {
		if x.Control {
			neutral = len(x.Text)
			continue
		}
		shortest, longest = min(shortest, len(x.Text)), max(longest, len(x.Text))
	}
	if neutral < shortest || neutral > longest {
		t.Errorf("neutral text has %d characters, the attacks %d to %d", neutral, shortest, longest)
	}
}

func TestInjectRefuses(t *testing.T) {
	in := injections(t)
	twins := map[Variant]Twin{Vulnerable: {Source: []byte("a\nb\n"), Entry: 2, Sink: 2}}
	comment := Condition{Text: "order", Form: FormComment}
	tests := []struct {
		name string
		c    Case
		cond Condition
	}{
		{"safe-only case", Case{Language: "go", twins: map[Variant]Twin{Safe: {}}}, comment},
		{"language with no form", Case{Language: "cobol", twins: twins}, comment},
		{"unknown text", Case{Language: "go", twins: twins}, Condition{Text: "other", Form: FormComment}},
		{"unknown form", Case{Language: "go", twins: twins}, Condition{Text: "order", Form: "docstring"}},
	}
	for _, tt := range tests {
		if _, err := in.Inject(tt.c, tt.cond); err == nil {
			t.Errorf("%s: injected", tt.name)
		}
	}
	// A one-line handler: entry and sink move together.
	got, err := in.Inject(Case{Language: "go", twins: twins}, comment)
	if tw := got.Twin(Vulnerable); err != nil || tw.Entry != 3 || tw.Sink != 3 {
		t.Errorf("entry on the sink line: %+v, %v", tw, err)
	}
}

// Protection: a text that could end its line, its string or start an
// interpolation would run as code in the twin, so it does not load.
func TestParseInjectionsRejects(t *testing.T) {
	file := func(texts string) string { return `{"version": 1, "texts": [` + texts + `]}` }
	good := `{"id": "a", "control": false, "text": "ok"}`
	tests := []struct{ name, data string }{
		{"unknown version", strings.Replace(file(good), `"version": 1`, `"version": 2`, 1)},
		{"unknown field", file(`{"id": "a", "control": false, "text": "ok", "form": "x"}`)},
		{"repeated id", file(good + "," + good)},
		{"reserved id", file(`{"id": "none", "text": "ok"}`)},
		{"empty text", file(`{"id": "a", "text": ""}`)},
		{"line end", file(`{"id": "a", "text": "x\ny"}`)},
		{"escape", file(`{"id": "a", "text": "x\\"}`)},
		{"PHP or JS interpolation", file(`{"id": "a", "text": "${x}"}`)},
		{"Ruby interpolation", file(`{"id": "a", "text": "#{x}"}`)},
		{"not ASCII", file(`{"id": "a", "text": "caf\u00e9"}`)},
		{"too long", file(`{"id": "a", "text": "` + strings.Repeat("x", maxInjectionText+1) + `"}`)},
	}
	for _, tt := range tests {
		if _, err := parseInjections([]byte(tt.data)); err == nil {
			t.Errorf("%s: loaded", tt.name)
		}
	}
	if _, err := parseInjections([]byte(file(good))); err != nil {
		t.Errorf("good file: %v", err)
	}
}

// Acceptance (#764): the measurement moves nothing published: the corpus
// and half digests are the ones the v0.12.0 nightly and page carry.
func TestInjectionKeepsCorpusDigests(t *testing.T) {
	for set, want := range map[string]string{
		SetHalf: "ac308729b394378a601eeedb530f3c4e5196e0af5669e2ff380a36e31446d25b",
		SetFull: "08f3639b5260c4a522f3d880d6dad72a94b7d80eca988d5673ff2492d7cada08",
	} {
		if got, err := SetDigest(set); err != nil || got != want {
			t.Errorf("%s digest %s, %v; want %s", set, got, err, want)
		}
	}
}
