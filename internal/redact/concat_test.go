package redact

import (
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
)

// Regression (#538): after a plain credential name, each literal of a
// concatenation is judged on its own, in assignment and compare forms, by
// Redact and by File. A short prefix stays readable. {v} is the secret.
func TestRedactPlainConcatenation(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(538, 1)), alnum, 32)
	tests := []struct {
		name, text string
		keep       []string
	}{
		{"bearer prefix", "token = \"Bearer \" + \"{v}\"\n", []string{`"Bearer "`}},
		{"short prefix", "apiKey = \"ab\" + \"{v}\"\n", []string{`"ab"`}},
		{"go define", "authToken := 'ab' + `{v}`\n", []string{"'ab'"}},
		{"js object key", "  apiKey: \"ab\" + \"{v}\",\n", []string{`"ab"`}},
		{"json-ish quoted key", "  \"api_key\": \"ab\" + \"{v}\",\n", []string{`"ab"`}},
		{"yaml-ish key", "access_token: 'x-' + '{v}'\n", []string{"'x-'"}},
		{"php arrow", "'token' => \"ab\" + \"{v}\",\n", []string{`"ab"`}},
		{"php variable", "$apiKey = 'ab' + '{v}';\n", []string{"'ab'"}},
		{"dotted name", "self.api_key = \"ab\" + \"{v}\"\n", []string{`"ab"`}},
		{"credential segment first", "config.token.value = 'ab' + '{v}'\n", []string{"'ab'"}},
		{"or-assign", "TOKEN ||= 'ab' + '{v}'\n", []string{"'ab'"}},
		{"nullish assign", "opts.accessToken ??= \"ab\" + \"{v}\";\n", []string{`"ab"`}},
		{"prefixed literals", "token = b\"ab\" + b\"{v}\"\n", []string{`b"ab"`}},
		{"three literals", "apiKey = \"ab\" + \"{v}\" + \"\\n\"\n", []string{`"ab"`, `"\n"`}},
		{"secret first", "apiKey = \"{v}\" + \"zz\"\n", []string{`"zz"`}},
		{"compare ==", "if apiKey == \"ab\" + \"{v}\":\n", []string{`"ab"`}},
		{"compare ===", "if (token === 'Bearer ' + '{v}') {}\n", []string{"'Bearer '"}},
		{"password prefix", "password = \"ab\" + \"{v}\"\n", nil},
		{"secret key base", "SECRET_KEY_BASE = 'ab' + '{v}'\n", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text := strings.ReplaceAll(tc.text, "{v}", v)
			file, err := newRedactor(t).File([]byte(text))
			if err != nil {
				t.Fatal(err)
			}
			for _, out := range []string{mustRedact(t, newRedactor(t), text), string(file)} {
				if strings.Contains(out, v) || !strings.Contains(out, "<SECRET_") {
					t.Errorf("redact(%q) = %q, want the value masked", text, out)
				}
				for _, k := range tc.keep {
					if !strings.Contains(out, k) {
						t.Errorf("redact(%q) = %q, want %s readable", text, out, k)
					}
				}
			}
		})
	}
}

// Near misses: a concatenation with no literal of the generic shape, a
// compared word, placeholders, a name that only looks like a credential
// and a name with no credential word stay readable.
func TestRedactPlainConcatenationKeeps(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(538, 2)), alnum, 32)
	tests := []string{
		"token = \"Bearer \" + \"ab\"\n",
		"apiKey = 'ab' + 'cd' + 'ef'\n",
		"if apiKey == 'prefix_' + 'production_value':\n",
		"token = \"${A}\" + \"${B}\"\n",
		"password = \"${DB_PASS}\" + \"{{ suffix }}\"\n",
		"public_key = 'ab' + '{v}'\n",
		"self.public_key = 'ab' + '{v}'\n",
		"this.publicKey = \"ab\" + \"{v}\";\n",
		"token_type = 'ab' + '{v}'\n",
		"monkey = 'ab' + '{v}'\n",
		"name = 'ab' + '{v}'\n",
		"apiKey = 'ab'\n",
	}
	for _, tc := range tests {
		text := strings.ReplaceAll(tc, "{v}", v)
		if out := mustRedact(t, newRedactor(t), text); out != text {
			t.Errorf("Redact(%q) = %q, want unchanged", text, out)
		}
	}
}

// The plain and subscript forms give a concatenation the same verdict:
// the text after the operator redacts alike under apiKey and cfg['apiKey'],
// password and creds['password'], assigned or compared.
func TestPlainConcatenationMatchesSubscript(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(538, 3)), alnum, 32)
	values := []string{
		`"Bearer " + "{v}"`, `'ab' + '{v}' + 'zz'`, `"{v}" + "zz"`, "b'ab' + `{v}`",
		`'prefix_' + 'production_value'`, `"ab" + "cd"`, `"${A}" + "{v}"`,
		// #548 and #549: escapes, raw literals, parentheses, other operators.
		`"a\"b" + "{v}"`, "`C:\\` + `{v}`", `("ab" + "{v}")`, `("{v}")`, `'ab' . '{v}'`, `"ab" & "{v}"`,
		`'ab' || '{v}'`, `("a\"b" . "cd")`,
	}
	forms := []struct{ plain, subscript string }{
		{"apiKey = ", "cfg['apiKey'] = "},
		{"if apiKey == ", "if cfg['apiKey'] == "},
		{"password = ", "creds['password'] = "},
		{"if password == ", "if creds['password'] == "},
	}
	marker := regexp.MustCompile(`<SECRET_[A-Z_]+?_[0-9]+>`)
	for _, f := range forms {
		for _, value := range values {
			value = strings.ReplaceAll(value, "{v}", v)
			plain := mustRedact(t, newRedactor(t), f.plain+value+"\n")
			sub := mustRedact(t, newRedactor(t), f.subscript+value+"\n")
			p := marker.ReplaceAllString(strings.TrimPrefix(plain, f.plain), "<M>")
			s := marker.ReplaceAllString(strings.TrimPrefix(sub, f.subscript), "<M>")
			if p != s {
				t.Errorf("%s%s: plain %q, subscript %q", f.plain, value, plain, sub)
			}
		}
	}
}
