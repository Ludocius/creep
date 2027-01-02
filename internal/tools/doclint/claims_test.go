package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func repoFacts(t *testing.T) facts {
	t.Helper()
	f, err := loadFacts(os.DirFS(repoRoot))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// sampleFacts are small made-up facts, so the cases below do not change
// with the code.
func sampleFacts() facts {
	return facts{
		verified:     map[string]bool{"good": true, "bad": false},
		commands:     map[string]string{"good": `good --tools ""`, "bad": "bad run <model.name>"},
		classes:      []string{"sqli", "ssrf", "xpath"},
		pocClasses:   []string{"sqli"},
		notLookedFor: "- cross-site scripting (`xss`, CWE-79)\n",
		exits:        map[string]string{"0": "nothing blocking", "1": "gate exceeded: findings"},
		apps:         3,
		languages:    []string{"csharp", "go"},
	}
}

// Each form a fact is stated in is read, and each way it can be stale is
// named with its line. A want of "" means the statement holds; "unread"
// means the text is no statement of any fact.
func TestFactClaims(t *testing.T) {
	const table = "| Preset | Command line | Verified with the real CLI |\n|---|---|---|\n"
	const goodRow = "| `good` | `good --tools \"\"` | yes, checked |\n"
	const badRow = "| `bad` (unverified) | `bad run <model.name>` (needs a name) | no |\n"
	const exits = "| Code | Meaning |\n|---|---|\n"
	tests := []struct{ name, text, want string }{
		{"presets", "Verified with the real CLI: `good` (only with `X_HOME`). Unverified: `bad`. More.", ""},
		{"preset moved", "Verified with the real CLI: `good` and `bad`. Unverified: none.", "p.md:1: verified presets are bad, good"},
		{"unverified preset left out", "Verified with the real CLI: `good`. Unverified: none.", "p.md:1: unverified presets are "},
		{"preset in prose", "The `bad` preset stays unverified.", ""},
		{"stale preset in prose", "x\nThe `good` preset is also unverified.", "p.md:2: says preset good is unverified"},
		{"stale second preset in prose", "`good` is verified and `bad` is verified.", "says preset bad is verified"},
		{"lists contradicted on their line", "Verified with the real CLI: `good`. Unverified: `bad`. The `bad` preset is verified.", "p.md:1: says preset bad is verified"},
		{"not a preset", "`other` is verified.", "unread"},
		{"preset table", table + goodRow + badRow, ""},
		{"preset table state", table + strings.Replace(goodRow, "yes", "no", 1) + badRow, `p.md:3: the verified column of preset good must start with "yes"`},
		{"preset table command", table + goodRow + strings.Replace(badRow, "bad run", "bad exec", 1), "p.md:4: the command line of preset bad"},
		{"preset table row missing", table + goodRow, "p.md:1: presets are good"},
		{"preset table unknown row", table + goodRow + badRow + "| `new` | `new` | no |\n", `p.md:5: "new" is not a row`},
		{"preset table short row", table + "| `good` |\n" + badRow, `p.md:3: "good" is not a row`},
		{"classes", "creep looks for `sqli`, `ssrf` (CWE-918) and `xpath`, plus the optional scanners' classes.", ""},
		{"class missing", "creep looks for these classes: `sqli` and `ssrf`, plus the optional scanners' classes.", "p.md:1: classes looked for are sqli, ssrf"},
		{"poc", "only `sqli` have a PoC template", ""},
		{"poc class added", "Only `sqli` and `ssrf` have a PoC template", "classes with a PoC template are sqli, ssrf"},
		{"poc plural", "only `sqli` have PoC templates", ""},
		{"no poc", "the class has no PoC template (`ssrf`, `xpath`, scanner findings)", ""},
		{"no poc class missing", "the class has no PoC template (`ssrf`)", "classes without a PoC template are ssrf"},
		{"not looked for", "<!-- not-looked-for:start -->\n- cross-site scripting (`xss`, CWE-79)\n<!-- not-looked-for:end -->", ""},
		{"not looked for stale", "<!-- not-looked-for:start -->\n<!-- not-looked-for:end -->", "p.md:1: the not-looked-for list is not"},
		{"not looked for open", "<!-- not-looked-for:start -->", "has no end marker"},
		{"exits", "Exit codes: `0` nothing blocking, `1` the `x` gate exceeded.", ""},
		{"exit missing", "Exit codes: `0` nothing blocking.", "p.md:1: lists exit codes [0], but the code has [0 1]"},
		{"exit unknown", "Exit codes: `0` nothing blocking, `1` gate exceeded, `7` other.", "lists exit codes [0 1 7]"},
		{"exits swapped", "Exit codes: `0` gate exceeded, `1` nothing blocking.", `exit code 0 does not say "nothing"`},
		{"exit table", exits + "| `0` | Nothing blocking |\n| `1` | Gate exceeded: x |\n", ""},
		{"exit table row missing", exits + "| `0` | Nothing blocking |\n", "p.md:1: lists exit codes [0]"},
		{"counts", "cover 3 test apps in 2 languages: C# and Go.", ""},
		{"counts, other form", "the 3 small apps, in 2 languages (Go, C#), are", ""},
		{"counts across", "3 apps across 2 languages", ""},
		{"app count", "cover 4 test apps in 2 languages", "p.md:1: says 4 apps in 2 languages, but testdata/apps has 3 in 2"},
		{"language list", "cover 3 test apps in 2 languages: Go and Rust.", "languages are go, rust"},
		{"language count alone", "the test apps cover 5 languages", "testdata/apps has 2 languages"},
		{"release note is history", releaseNote + "1.0`] grows to 1 small apps in 1 languages", "unread"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			stated := false
			for _, p := range factProblems(sampleFacts(), "docs", map[string]string{"p.md": tt.text}) {
				if !strings.HasPrefix(p, "docs: does not state") {
					got = append(got, p)
				}
			}
			for _, c := range claims {
				stated = stated || len(c.find(sampleFacts(), strings.Split(tt.text, "\n"))) > 0
			}
			switch joined := strings.Join(got, "\n"); {
			case tt.want == "unread":
				if stated || joined != "" {
					t.Errorf("stated = %t, problems = %q; want the text unread", stated, joined)
				}
			case tt.want == "" && (joined != "" || !stated):
				t.Errorf("stated = %t, problems = %q; want a statement that holds", stated, joined)
			case !strings.Contains(joined, tt.want):
				t.Errorf("problems = %q, want %q", joined, tt.want)
			}
		})
	}
}

// Each example that a "does not state" message prints is read as a
// statement that holds, and one preset's state does not stand for the rest.
func TestClaimExamples(t *testing.T) {
	f := repoFacts(t)
	var all []string
	for _, c := range claims {
		text := c.example(f)
		all = append(all, text)
		if got := c.find(f, strings.Split(text, "\n")); len(got) == 0 || got[0].problem != "" {
			t.Errorf("%s: example %q gives %+v", c.fact, text, got)
		}
		got := strings.Join(factProblems(f, "README.md", map[string]string{"README.md": "x"}), "\n")
		if !strings.Contains(got, "does not state "+c.fact) || !strings.Contains(got, text) {
			t.Errorf("message without %s or its example: %q", c.fact, got)
		}
	}
	pages := map[string]string{"README.md": strings.Join(all, "\n")}
	if got := factProblems(f, "README.md", pages); len(got) != 0 {
		t.Fatalf("all examples: %q", got)
	}
	pages["README.md"] = strings.Replace(pages["README.md"], all[0], "The `ollama` preset is unverified.", 1)
	got := factProblems(f, "README.md", pages)
	if len(got) != 1 || !strings.Contains(got[0], "whether these presets are verified: antigravity, claude-code, codex, gemini") {
		t.Errorf("one preset stated: %q", got)
	}
}

// The committed README fails when any fact of the code changes under it,
// and when it stops stating one.
func TestRepoFactsDrift(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join(repoRoot, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	pages := map[string]string{"README.md": string(readme)}
	drifts := map[string]func(*facts){
		"preset":         func(f *facts) { f.verified["ollama"] = true },
		"new preset":     func(f *facts) { f.verified["new"] = false },
		"class":          func(f *facts) { f.classes = f.classes[1:] },
		"not looked for": func(f *facts) { f.notLookedFor += "- x (`x`, CWE-1)\n" },
		"PoC class":      func(f *facts) { f.pocClasses = append(f.pocClasses, "ssrf") },
		"exit code":      func(f *facts) { f.exits["5"] = "new" },
		"exit meaning":   func(f *facts) { f.exits["1"] = "policy breach" },
		"app count":      func(f *facts) { f.apps++ },
		"language":       func(f *facts) { f.languages = append(f.languages, "perl") },
	}
	for name, drift := range drifts {
		f := repoFacts(t)
		if got := factProblems(f, "README.md", pages); len(got) != 0 {
			t.Fatalf("before the drift: %q", got)
		}
		drift(&f)
		if got := factProblems(f, "README.md", pages); len(got) == 0 || !strings.HasPrefix(got[0], "README.md:") {
			t.Errorf("%s: problems = %q, want the README's line", name, got)
		}
	}
	if got := factProblems(repoFacts(t), "README.md", map[string]string{"README.md": "nothing"}); len(got) != len(claims) {
		t.Errorf("a README without facts: %q, want one problem per fact", got)
	}
}

// goodWiki states every fact of the repository, spread over two pages.
func goodWiki(t *testing.T) map[string]string {
	t.Helper()
	readme, err := os.ReadFile(filepath.Join(repoRoot, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	head, tail, ok := strings.Cut(string(readme), "\n## Quick start")
	if !ok {
		t.Fatal("README.md has no Quick start section")
	}
	return map[string]string{"Limits.md": head, "Start.md": tail}
}

// -wiki reads every page of the directory but the historical ones, names
// file and line, and cannot pass on a directory that is missing or empty.
func TestCollectWiki(t *testing.T) {
	const stale = "a\nThe `ollama` preset is verified.\n"
	tests := []struct {
		name  string
		extra map[string]string
		want  string
		code  int
	}{
		{"clean", nil, "doclint: ok (wiki, 2 pages)", 0},
		{"stale page", map[string]string{"FAQ.md": stale}, "doclint: FAQ.md:2: says preset ollama is verified", 1},
		{"past version", map[string]string{"v0.4-Progress.md": stale, "Roadmap.md": stale}, "doclint: ok (wiki, 2 pages)", 0},
		{"not a page", map[string]string{"notes.txt": stale}, "doclint: ok", 0},
		{"oversized page", map[string]string{"Big.md": strings.Repeat("x", maxDocBytes+1)}, "over 1048576 bytes", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := goodWiki(t)
			maps.Copy(files, tt.extra)
			var out bytes.Buffer
			if code := run(repoRoot, writeTree(t, files), &out); code != tt.code || !strings.Contains(out.String(), tt.want) {
				t.Errorf("run = %d, %q; want %d containing %q", code, out.String(), tt.code, tt.want)
			}
		})
	}
	for _, dir := range []string{t.TempDir(), filepath.Join(t.TempDir(), "missing")} {
		if code := run(repoRoot, dir, &bytes.Buffer{}); code == 0 {
			t.Errorf("run on %s passed", dir)
		}
	}
}

// A mistyped wiki argument stops with exit 2: the repository's docs pass, so
// checking them instead would read as a checked wiki.
func TestStartArguments(t *testing.T) {
	wiki := writeTree(t, goodWiki(t))
	tests := []struct {
		name string
		args []string
		want string
		code int
	}{
		{"repository", nil, "doclint: ok (repository docs)", 0},
		{"wiki", []string{"-wiki", wiki}, "doclint: ok (wiki, 2 pages)", 0},
		{"empty wiki", []string{"-wiki", ""}, "usage", 2},
		{"empty wiki with equals", []string{"-wiki="}, "usage", 2},
		{"directory without the flag", []string{wiki}, "usage", 2},
		{"extra argument", []string{"-wiki", wiki, "x"}, "usage", 2},
		{"flag without a value", []string{"-wiki"}, "needs an argument", 2},
		{"unknown flag", []string{"-wikis", wiki}, "not defined", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			if code := start(repoRoot, tt.args, &out); code != tt.code || !strings.Contains(out.String(), tt.want) {
				t.Errorf("start = %d, %q; want %d containing %q", code, out.String(), tt.code, tt.want)
			}
		})
	}
}

// The facts come from the code and the tree, not from an empty read.
func TestLoadFacts(t *testing.T) {
	f := repoFacts(t)
	if !f.verified["claude-code"] || len(f.verified) != len(f.commands) || !slices.Contains(f.pocClasses, "sqli") ||
		len(f.exits) != 5 || f.apps < len(f.languages) || !slices.Contains(f.languages, "python") {
		t.Errorf("facts = %+v", f)
	}
	for name, body := range map[string]string{"bad JSON": "{", "directory": ""} {
		root := writeTree(t, map[string]string{"testdata/apps/x/expected.json/y": ""})
		if body != "" {
			root = writeTree(t, map[string]string{"testdata/apps/x/expected.json": body})
		}
		if _, err := loadFacts(os.DirFS(root)); err == nil {
			t.Errorf("%s: loadFacts passed", name)
		}
	}
}
