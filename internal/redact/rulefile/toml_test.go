package rulefile

import (
	"reflect"
	"strings"
	"testing"
)

// The reader once skipped indented lines and every key after an allowlist
// block, so a rule key placed there, or indented by mistake, was dropped
// without a word (issue #70). Each case names the line and the reason.
func TestParseRulesRejectsMisplacedKeys(t *testing.T) {
	t.Parallel()
	const rule = "[[rules]]\nid = \"a\"\nregex = '''abc'''\n"
	tests := []struct {
		name, toml, want string
	}{
		{"indented key", rule + "  keywords = [\"abc\"]\n", "line 4: indented line outside an array"},
		{"tab-indented key", rule + "\tsecretGroup = 1\n", "line 4: indented line outside an array"},
		{"indented comment", rule + "  # note\n", "line 4: indented line"},
		{"regex after allowlist", rule + "[[rules.allowlists]]\nregexes = ['''x''']\nregex = '''def'''\n", "line 6: rule key regex after an allowlist block"},
		{"keywords after allowlist", rule + "[[rules.allowlists]]\nkeywords = [\"abc\"]\n", "line 5: rule key keywords after an allowlist block"},
		{"secretGroup after allowlist", rule + "[[rules.allowlists]]\nsecretGroup = 1\n", "rule key secretGroup after an allowlist block"},
		{"id after allowlist", rule + "[[rules.allowlists]]\nid = \"b\"\n", "rule key id after an allowlist block"},
		{"rule key in global allowlist", "[allowlist]\nregex = '''x'''\n", "line 2: unknown key regex in [allowlist]"},
		{"unknown rule key", rule + "regexes = ['''x''']\n", "line 4: unknown key regexes in [[rules]]"},
		{"misspelled rule key", rule + "secretgroup = 1\n", "unknown key secretgroup"},
		{"unknown top key", "extend = true\n", "unknown key extend in the top level"},
		{"duplicate rule key", rule + "regex = '''def'''\n", "line 4: duplicate key regex"},
		{"duplicate keywords", rule + "keywords = [\"a\"]\nkeywords = [\n    \"b\",\n]\n", "duplicate key keywords"},
		{"rule allowlist before a rule", "[[rules.allowlists]]\n", "outside a rule"},
		{"rule allowlist after global", "[allowlist]\n[[rules.allowlists]]\n", "outside a rule"},
		{"stray closing bracket", rule + "]\n", "unsupported syntax"},
		{"unclosed array", rule + "keywords = [\n    \"a\",", "array keywords is not closed"},
		{"unindented element", rule + "keywords = [\n\"a\",\n]\n", "want an indented element"},
		{"blank line in array", rule + "keywords = [\n\n]\n", "want an indented element"},
		{"key inside allowlist array", rule + "[[rules.allowlists]]\nregexes = [\n    regex = 'x'\n]\n", "want a quoted element"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			specs, err := parseRules([]byte(tc.toml))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("parseRules error = %v (specs %+v), want %q", err, specs, tc.want)
			}
		})
	}
}

// The keys the reader drops on purpose (description, entropy, path and the
// allowlist keys) still parse, in every table the embedded files use them in.
func TestParseRulesAcceptsIgnoredKeys(t *testing.T) {
	t.Parallel()
	toml := "title = \"t\"\nminVersion = \"v8\"\n" +
		"[allowlist]\ndescription = \"d\"\nregexTarget = \"line\"\nstopwords = [\"a\"]\npaths = [\n    '''x''','''y''',\n]\n" +
		"[[rules]]\nid = \"r\"\ndescription = \"d\"\nregex = '''abc'''\nentropy = 3.5\npath = '''\\.php$'''\nkeywords = [\"abc\"]\n" +
		"[[rules.allowlists]]\ncondition = \"AND\"\ndescription = \"d\"\npaths = ['''p''']\n" +
		"[[rules.allowlists]]\nregexes = [\n    \"q\",\n]\n" +
		"[[rules]]\nid = \"s\"\nregex = '''def'''\n"
	specs, err := parseRules([]byte(toml))
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 2 || specs[0].Regex != "abc" || specs[1].ID != "s" {
		t.Fatalf("specs = %+v, want rules r and s", specs)
	}
}

func TestParseRulesRejectsUnsupportedSyntax(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, toml string
	}{
		{"multiline regex", "[[rules]]\nid = \"a\"\nregex = '''abc\n"},
		{"basic string regex", "[[rules]]\nid = \"a\"\nregex = \"abc\"\n"},
		{"escaped id", "[[rules]]\nid = \"a\\\"b\"\n"},
		{"bad id", "[[rules]]\nid = \"A B\"\n"},
		{"duplicate id", "[[rules]]\nid = \"a\"\n[[rules]]\nid = \"a\"\n"},
		{"unknown table", "[extend]\n"},
		{"unknown syntax", "[[rules]]\nid.x = \"a\"\n"},
		{"bad secretGroup", "[[rules]]\nid = \"a\"\nsecretGroup = x\n"},
		{"negative secretGroup", "[[rules]]\nid = \"a\"\nsecretGroup = -1\n"},
		{"keyword with quote", "[[rules]]\nid = \"a\"\nkeywords = [\"a\\\"b\"]\n"},
		{"keywords not array", "[[rules]]\nid = \"a\"\nkeywords = \"a\"\n"},
		{"bad keyword line", "[[rules]]\nid = \"a\"\nkeywords = [\n    abc,\n]\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseRules([]byte(tc.toml)); err == nil {
				t.Fatalf("parseRules(%q) succeeded, want error", tc.toml)
			}
		})
	}
}

func TestParseRulesIgnoresAllowlists(t *testing.T) {
	t.Parallel()
	toml := "[allowlist]\nregexes = [\n    '''x''',\n]\n" +
		"[[rules]]\nid = \"r\"\nregex = '''abc'''\nkeywords = [\"Abc\", \"<add key=\"]\n" +
		"[[rules.allowlists]]\nregexTarget = \"match\"\nregexes = ['''ignored''']\nstopwords = [\n    \"zzz\", \"yyy\",\n]\n" +
		"[[rules]]\nid = \"s\"\nregex = '''def'''\nkeywords = [\n    \"de\",\n    \"ef\",\n]\nsecretGroup = 0\n"
	specs, err := parseRules([]byte(toml))
	if err != nil {
		t.Fatal(err)
	}
	if len(specs) != 2 || specs[0].Regex != "abc" || specs[1].Regex != "def" {
		t.Fatalf("specs = %+v, want rules abc and def", specs)
	}
	if got := strings.Join(specs[0].Keywords, "|"); got != "abc|<add key=" {
		t.Errorf("single-line keywords = %q", got)
	}
	if got := strings.Join(specs[1].Keywords, "|"); got != "de|ef" {
		t.Errorf("multi-line keywords = %q", got)
	}
}

// An uppercase keyword would never match the lowercased text, so its rule
// would never run: both array forms are lowercased.
func TestParseRulesLowercasesKeywords(t *testing.T) {
	t.Parallel()
	for name, keywords := range map[string]string{
		"single-line": "[\"AKIA\", \"Ghp_\"]",
		"multi-line":  "[\n    \"AKIA\",\n    \"Ghp_\",\n]",
	} {
		t.Run(name, func(t *testing.T) {
			specs, err := parseRules([]byte("[[rules]]\nid = \"a\"\nregex = '''abc'''\nkeywords = " + keywords + "\n"))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Join(specs[0].Keywords, "|"); got != "akia|ghp_" {
				t.Errorf("keywords = %q, want them lowercased", got)
			}
		})
	}
}

func TestParseRulesRejectsNestedQuotes(t *testing.T) {
	t.Parallel()
	_, err := parseRules([]byte("[[rules]]\nid = \"a\"\nregex = '''ab'''cd'''\n"))
	if err == nil || !strings.Contains(err.Error(), "line 3: key regex: nested '''") {
		t.Fatalf("error = %v, want the nested quotes refused", err)
	}
}

func TestParseRulesIDLength(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		length int
		ok     bool
	}{
		{"at the limit", 80, true},
		{"over the limit", 81, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseRules([]byte("[[rules]]\nid = \"" + strings.Repeat("a", tc.length) + "\"\nregex = '''abc'''\n"))
			if tc.ok && err != nil {
				t.Fatalf("an id of %d characters: %v", tc.length, err)
			}
			if !tc.ok && (err == nil || !strings.Contains(err.Error(), "invalid id")) {
				t.Fatalf("an id of %d characters: error %v, want invalid id", tc.length, err)
			}
		})
	}
}

// A Windows checkout can give the rules files CRLF line ends.
func TestParseRulesReadsCRLF(t *testing.T) {
	t.Parallel()
	lf := "# note\n\n[[rules]]\nid = \"a\"\nregex = '''abc'''\nsecretGroup = 1\nkeywords = [\n    \"abc\",\n]\n" +
		"[[rules.allowlists]]\nregexes = [\n    '''x''',\n]\n"
	want, err := parseRules([]byte(lf))
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseRules([]byte(strings.ReplaceAll(lf, "\n", "\r\n")))
	if err != nil {
		t.Fatalf("CRLF: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CRLF rules = %+v, want the LF ones %+v", got, want)
	}
}

// Parse keeps the files' order, names each rule's file, names the file in
// an error, and refuses an id two files share.
func TestParseTwoFiles(t *testing.T) {
	t.Parallel()
	rule := func(id string) []byte { return []byte("[[rules]]\nid = \"" + id + "\"\nregex = '''abc'''\n") }
	tests := []struct {
		name    string
		second  []byte
		wantErr string
	}{
		{"distinct ids", rule("b"), ""},
		{"shared id", rule("a"), "rule a: duplicate id"},
		{"bad second file", []byte("extend = true\n"), "two.toml: line 1: unknown key extend"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rules, err := Parse(File{Name: "one.toml", Data: rule("a")}, File{Name: "two.toml", Data: tc.second})
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			want := []Rule{{ID: "a", Regex: "abc", File: "one.toml"}, {ID: "b", Regex: "abc", File: "two.toml"}}
			if err != nil || !reflect.DeepEqual(rules, want) {
				t.Fatalf("rules = %+v, %v; want %+v", rules, err, want)
			}
		})
	}
}
