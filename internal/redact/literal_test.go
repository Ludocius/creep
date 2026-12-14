package redact

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// literalValues are the values #548 and #549 found sent after a credential
// key, with the literals that must stay readable under a generic key word.
// {v} is the secret.
var literalValues = []struct {
	name, value string
	keep        []string
}{
	// #548: an escape in an earlier literal does not end it.
	{"escaped double quote", `"a\"b" + "{v}"`, []string{`"a\"b"`}},
	{"escaped single quote", `'a\'b' + '{v}'`, []string{`'a\'b'`}},
	{"escaped backtick", "`a\\`b` + `{v}`", []string{"`a\\`b`"}},
	{"escaped backslash", `"a\\" + "{v}"`, []string{`"a\\"`}},
	{"escaped quote last", `"ab" + "{v}" + "\""`, []string{`"ab"`}},
	{"go raw backslash", "`C:\\` + `{v}`", []string{"`C:\\`"}},
	{"rust raw backslash", `r"C:\" + "{v}"`, []string{`r"C:\"`}},
	{"c# verbatim backslash", `@"C:\keys\" + "{v}"`, []string{`@"C:\keys\"`}},
	// Tester T1 on #552: a final backslash escapes nothing in Visual Basic,
	// SQL and Pascal, as main read every literal before #548.
	{"vb final backslash", `"C:\" + "{v}"`, []string{`"C:\"`}},
	{"sql final backslash", `'C:\' + '{v}'`, []string{`'C:\'`}},
	{"lone backslash", `'\' + '{v}'`, []string{`'\'`}},
	{"odd backslashes", `"a\\\" + "{v}"`, []string{`"a\\\"`}},
	{"raw then final backslash", "`C:\\` + \"C:\\\" + \"{v}\"", []string{"`C:\\`", `"C:\"`}},
	{"python raw single", `r'C:\' + '{v}'`, []string{`r'C:\'`}},
	{"upper raw prefix", `R"C:\" + "{v}"`, []string{`R"C:\"`}},
	// #549: parentheses and operators other than "+".
	{"parenthesized literal", `("{v}")`, nil},
	{"parenthesized concat", `("ab" + "{v}")`, []string{`"ab"`}},
	{"nested parentheses", `( ("ab" + "{v}") )`, []string{`"ab"`}},
	{"php dot", `'ab' . '{v}'`, []string{"'ab'"}},
	{"php dot glued", `'ab'.'{v}'`, []string{"'ab'"}},
	{"vb ampersand", `"ab" & "{v}"`, []string{`"ab"`}},
	{"sql pipes", `'ab' || '{v}'`, []string{"'ab'"}},
	{"mixed operators", `("ab" . 'cd' & "{v}")`, []string{`"ab"`, "'cd'"}},
}

// literalForms put a value after a credential key: plain, subscript and
// compared, under a generic and a password word. generic tells whether a
// short prefix stays readable.
var literalForms = []struct {
	name, prefix string
	generic      bool
}{
	{"plain", "apiKey = ", true},
	{"plain or-assign", "TOKEN ||= ", true},
	{"sql variable", "SET @api_key = ", true},
	{"plain object key", `  "api_key": `, true},
	{"plain compare", "if apiKey == ", true},
	{"plain not-equal", "if token != ", true},
	{"subscript", "cfg['apiKey'] = ", true},
	{"subscript compare", "if cfg['apiKey'] != ", true},
	{"lookup compare", `if os.getenv("API_TOKEN") == `, true},
	{"password plain", "password = ", false},
	{"password subscript", "creds['password'] = ", false},
	{"password compare", "if secret !== ", false},
}

// Regression (#548, #549): each value is masked in every form, by Redact
// and by File, and its short prefix stays readable under a generic word.
func TestRedactLiteralForms(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(548, 1)), alnum, 31) + "7"
	for _, f := range literalForms {
		for _, val := range literalValues {
			text := f.prefix + strings.ReplaceAll(val.value, "{v}", v) + "\n"
			keep := val.keep
			if !f.generic {
				keep = nil
			}
			assertMasked(t, f.name+"/"+val.name, text, v, keep)
		}
	}
}

// Regression (#549): a type annotation between a name and its "=" does not
// hide the value, whether one literal, a concatenation or in parentheses.
func TestRedactTypeAnnotatedValues(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(549, 1)), alnum, 31) + "7"
	names := []string{
		"token: str = ", "val token: String = ", "var apiKey: String? = ", "let apiKey: string | undefined = ",
		"api_key: Optional[str] = ", "authToken: Map<String, String> = ", "def f(token: Final[str] = ",
		"password: str = ", "client_secret: Final = ", "var apiKey string = ", "\tvar authToken string = ",
	}
	values := []string{`"{v}"`, `'ab' + '{v}'`, `("ab" + "{v}")`, `"ab" . "{v}"`, `"a\"b" + "{v}"`}
	for _, name := range names {
		for _, value := range values {
			text := name + strings.ReplaceAll(value, "{v}", v) + "\n"
			assertMasked(t, name, text, v, nil)
		}
	}
}

// assertMasked checks that Redact and File both hide v in text, name a
// secret, and leave each of keep readable.
func assertMasked(t *testing.T, name, text, v string, keep []string) {
	t.Helper()
	file, err := newRedactor(t).File([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	for _, out := range []string{mustRedact(t, newRedactor(t), text), file} {
		if strings.Contains(out, v) || !strings.Contains(out, "<SECRET_") {
			t.Errorf("%s: redact(%q) = %q, want the value masked", name, text, out)
		}
		for _, k := range keep {
			if !strings.Contains(out, k) {
				t.Errorf("%s: redact(%q) = %q, want %s readable", name, text, out, k)
			}
		}
	}
}

// Near misses of the new forms stay readable: short or word values, a
// placeholder, a literal that is not the assigned value (a call's argument,
// a method on a literal, a later parameter's default), a harmless name, an
// annotation with no literal and a short value after "&&", which #556
// reads as a fallback.
func TestRedactLiteralFormsKeeps(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(548, 2)), alnum, 31) + "7"
	tests := []string{
		`token = "a\"b" + "cd"` + "\n",
		`apiKey = 'it\'s' + ' ok'` + "\n",
		"token := `C:\\` + `x`\n",
		`token = ("ab")` + "\n",
		`token = ("Bearer " + token_value)` + "\n",
		`token = 'ab' . 'cd'` + "\n",
		`token = "ab" & "cd"` + "\n",
		`token = 'ab' || 'cd'` + "\n",
		`token = ready && "on"` + "\n",
		`token: str = "short"` + "\n",
		`token: Optional[str] = None` + "\n",
		`var token string = "hello world, not a key"` + "\n",
		`var apiKey string = "ab" + "cd"` + "\n",
		`if key in d: x = "ab" + "{v}"` + "\n",
		`token: str = "${API_TOKEN}"` + "\n",
		`def f(token: str, name = "abcdefghijklmnop7"):` + "\n",
		`token = getToken("abcdefghijkl7")` + "\n",
		`token = "abc".replace("abcdefghijk7", "y")` + "\n",
		`url = "x" . "{v}"` + "\n",
		`public_key: str = "ab" + "{v}"` + "\n",
		`self.public_key = ("ab" + "{v}")` + "\n",
		`token_type: str = ("{v}")` + "\n",
		`if apiKey == ("prefix_" + "production_value")` + "\n",
		`apiKey = ("${API_KEY}" + "{{ suffix }}")` + "\n",
	}
	for _, tc := range tests {
		text := strings.ReplaceAll(tc, "{v}", v)
		if out := mustRedact(t, newRedactor(t), text); out != text {
			t.Errorf("Redact(%q) = %q, want unchanged", text, out)
		}
	}
}

// literalShapes are the #548 and #549 forms repeated on one line, so every
// match reads further literals: escapes, raw literals that a raw reading
// joins, annotations, parentheses and each concatenation operator.
var literalShapes = map[string]string{
	"escaped literals": `api_key = "a\"b" + 'c\'d' + "e\\" + ` + "`f\\`g` + ",
	"raw literals":     "token := `C:\\` + `Ab3x9Ab3x9` + r\"C:\\\" + @\"D:\\\" + \"E:\\\" + 'F:\\' + ",
	"typed values":     `token: Optional[str] = ("ab" . "Ab3x9Ab3x9" & 'x' || `,
	// The #556 forms: leads, prefixes, operators, mixed readings, heredocs
	// and continued lines.
	"assignment forms": `$token .= os.getenv("X") || str(u8"ab" .. "Ab3x9Ab3x9" ~ $@"C:` + bs + `" ++ N'x' <> `,
	"mixed readings":   `token = "a` + bs + `"b" + "C:` + bs + `" + "Ab3x9` + bs + `" + `,
	"continued lines":  `token = "ab" +` + "\n" + ` $token = <<<EOT` + "\n" + `Ab3x9Ab3x9 " + `,
}

// The literal forms stay linear: one 64 KiB call takes about as long as 16
// calls on 4 KiB, the same bytes, while a quadratic path takes up to 16
// times as long. The literal readers have no part hook to count work
// through, so time alone is compared, as in TestEscapedFormsAreLinear: each
// side keeps its fastest of several interleaved rounds, so load on the
// runner, which only adds time, hardly moves the ratio (#658).
func TestLiteralFormsAreLinear(t *testing.T) {
	skipUnderRace(t)
	if testing.Short() {
		t.Skip("slow")
	}
	const maxRatio, rounds, small = 4, 5, 4 << 10
	const calls = MaxInputBytes / small
	r := newRedactor(t)
	for name, unit := range literalShapes {
		smallText := strings.Repeat(unit, small/len(unit))
		largeText := strings.Repeat(smallText, calls)
		smallTime, largeTime := time.Duration(1<<63-1), time.Duration(1<<63-1)
		for range rounds {
			smallTime = min(smallTime, timeRedact(t, r, smallText, calls))
			largeTime = min(largeTime, timeRedact(t, r, largeText, 1))
		}
		ratio := float64(largeTime) / float64(max(smallTime, time.Millisecond))
		t.Logf("%s: one call on %d bytes in %s, %d on %d bytes in %s: ratio %.2f",
			name, len(largeText), largeTime, calls, len(smallText), smallTime, ratio)
		if ratio > maxRatio {
			t.Errorf("%s: one call on %d bytes took %s, %d calls on %d bytes %s: ratio %.1f over %d",
				name, len(largeText), largeTime, calls, len(smallText), smallTime, ratio, maxRatio)
		}
	}
}
