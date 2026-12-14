package redact

import (
	"math/rand/v2"
	"regexp/syntax"
	"slices"
	"strings"
	"testing"
)

// bs is a backslash, built at run time so no tool rewrites it.
var bs = string(rune(92))

// Regression (#556): a value in each assignment form the issue lists is
// masked after a credential key, by Redact and by File, in the plain,
// subscript and compared forms where they apply. {v} is the secret.
func TestRedactAssignmentForms(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(556, 1)), alnum, 31) + "7"
	for _, tc := range assignmentForms {
		text := strings.ReplaceAll(tc.text, "{v}", v) + "\n"
		if out := mustRedact(t, newRedactor(t), text); strings.Contains(out, v) {
			t.Errorf("%s: Redact(%q) = %q, value leaked", tc.name, text, out)
		}
		out, err := newRedactor(t).File([]byte(text))
		if err != nil || strings.Contains(out, v) {
			t.Errorf("%s: File(%q) = %q, %v, value leaked", tc.name, text, out, err)
		}
	}
}

// Every detector of the #556 forms whose regex reads a row also has its
// gate open there, so a narrower gate cannot drop a form while another
// rule still hides the value in the test above (auditor A7 on #604).
func TestAssignmentFormsOpenTheirGates(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(556, 3)), alnum, 31) + "7"
	for _, tc := range assignmentForms {
		text := strings.ReplaceAll(tc.text, "{v}", v) + "\n"
		for i, d := range slices.Concat(assignDetectors, continuedDetectors) {
			if d.re.MatchString(text) && !d.applies(text) {
				t.Errorf("%s: detector %d reads %q, its gate stays shut", tc.name, i, text)
			}
		}
	}
}

// assignmentForms are the #556 forms; {v} is the secret.
var assignmentForms = []struct{ name, text string }{
	{"vb dim", `Dim token As String = "{v}"`},
	{"vb dim password", `Dim password As String = "ab" & "{v}"`},
	{"tsql declare", `DECLARE @token NVARCHAR(100) = '{v}'`},
	{"tsql declare password", `DECLARE @password VARCHAR(MAX) = N'{v}'`},
	{"tsql declare as", `DECLARE @api_key AS NVARCHAR(64) = '{v}'`},
	{"php append", `$token .= 'a' . '{v}';`},
	{"php append password", `$password .= 'a' . '{v}';`},
	{"plus assign", `token += "{v}"`},
	{"plus assign password", `password += "{v}"`},
	{"vb append", `token &= "{v}"`},
	{"d append", `token ~= "{v}"`},
	{"scala append", `token ++= "{v}"`},
	{"subscript append", `$cfg['token'] .= '{v}';`},
	{"csharp interpolated verbatim", `token = $@"{v}"`},
	{"csharp verbatim interpolated", `token = @$"{v}"`},
	{"csharp interpolated", `apiKey = $"{v}"`},
	{"cpp u8", `token = u8"{v}"`},
	{"cpp wide", `token = L"{v}"`},
	{"tsql unicode", `token = N'{v}'`},
	{"postgres escape", `token = E'{v}'`},
	{"subscript prefix", `cfg['token'] = u8"{v}"`},
	{"compared prefix", `if token != L"{v}"`},
	{"compared equal prefix", `if token == u8"{v}"`},
	{"subscript compared prefix", `if cfg['token'] == u8"{v}"`},
	{"lua concat", `token = "a" .. "{v}"`},
	{"d concat", `token = "a" ~ "{v}"`},
	{"elixir concat", `token = "a" <> "{v}"`},
	{"haskell concat", `token = "a" ++ "{v}"`},
	{"logical and", `token = "a" && "{v}"`},
	{"null coalescing literal", `token = "" ?? "{v}"`},
	{"subscript other operator", `cfg['token'] += "a" ~ "{v}"`},
	{"compared other operator", `if apiKey != "a" .. "{v}"`},
	{"fallback or", `token = os.getenv("X") || "{v}"`},
	{"fallback python", `token = os.getenv("X") or "{v}"`},
	{"fallback nullish", `token = process.env.X ?? "{v}"`},
	{"fallback elvis", `val token = System.getenv("X") ?: "{v}"`},
	{"fallback variable", `token = x ?? "{v}"`},
	{"fallback object", `  apiToken: process.env.TOKEN || "{v}",`},
	{"fallback subscript", `cfg['token'] = env["X"] || "{v}"`},
	{"fallback password", `password = os.getenv("X") || "{v}"`},
	{"wrap str", `token = str("{v}")`},
	{"wrap string from", `let token = String::from("{v}");`},
	{"wrap new string", `token = new String("{v}")`},
	{"wrap byte slice", `token := []byte("{v}")`},
	{"wrap secret", `api_key = SecretStr("{v}")`},
	{"wrap subscript", `cfg['token'] = str("{v}")`},
	{"annotated subscript", `cfg['token']: str = "{v}"`},
	{"annotated subscript password", `cfg['password']: str = "{v}"`},
	{"php heredoc", "$token = <<<EOT\n{v}\nEOT;"},
	{"php nowdoc", "$token = <<<'EOT'\n{v}\nEOT;"},
	{"ruby squiggly heredoc", "TOKEN = <<~EOS\n  {v}\nEOS"},
	{"heredoc password", "$password = <<<EOT\n{v}\nEOT;"},
	{"continued operator at end", "token = \"a\" +\n    \"{v}\""},
	{"continued operator at start", "token = (\"a\"\n    + \"{v}\")"},
	{"continued backslash", "token = \"a\" + " + bs + "\n    \"{v}\""},
	{"continued backslash adjacent", "token = \"a\" " + bs + "\n    \"{v}\""},
	{"continued vb", "token = \"a\" & _\n    \"{v}\""},
	{"continued subscript", "cfg['token'] = \"a\" +\n    \"{v}\""},
	{"continued password", "password = \"a\" .\n    '{v}';"},
	{"mixed readings", `token = "a` + bs + `"b" + "C:` + bs + `" + "{v}"`},
	{"mixed readings subscript", `cfg['token'] = "a` + bs + `"b" + "C:` + bs + `" + "{v}"`},
	{"mixed readings compared", `if token != "a` + bs + `"b" + "C:` + bs + `" + "{v}"`},
	// Tester T1 and T2 on #604: a continued concatenation after a
	// declared type or an annotation, a fallback after a method chain
	// and after PowerShell's $env:X.
	{"continued vb declaration", "Dim token As String = \"a\" & _\n    \"{v}\""},
	{"continued tsql declaration", "DECLARE @token NVARCHAR(100) = 'a' +\n    '{v}'"},
	{"continued annotation", "token: str = \"a\" +\n    \"{v}\""},
	{"continued go typed", "var token string = \"a\" +\n    \"{v}\""},
	{"continued generic annotation", "token: Optional[str] = (\"a\"\n    + \"{v}\")"},
	{"fallback method chain", `token = config.get("a").get("b") || "{v}"`},
	{"fallback powershell env", `$token = $env:X ?? "{v}"`},
	// Auditor A7 on #604: the first literal on the next line, after a
	// leading operator.
	{"continued leading operator", "token =\n    + \"{v}\""},
	{"continued leading operator in parentheses", "token = (\n    + \"{v}\")"},
	{"continued leading operator password", "password =\n    . '{v}';"},
	// Tester T6 on #604: a backslash continuation right after "(".
	{"continued backslash in parentheses", "token = ( " + bs + "\n    \"{v}\")"},
}

// Regression (auditor A1 on #604): a literal before "&&", "??", "?:" or
// "or" is an alternative, not a part of a concatenation, so the #547 prose
// and URL spare does not apply to it: what main masked alone stays masked.
func TestRedactAlternativesJudgedAlone(t *testing.T) {
	t.Parallel()
	tests := []struct{ text, masked string }{
		{`token: str = "correct horse battery staple" ?? "x1"`, "correct horse battery staple"},
		{`token: str = "Enter to continue" ?? "other value"`, "Enter to continue"},
		{`token: str = "correct horse battery staple" or "x1"`, "correct horse battery staple"},
		{`token: str = "correct horse battery staple" && "x1"`, "correct horse battery staple"},
		{`cfg['token'] = "correct horse battery staple" ?: "x1"`, "correct horse battery staple"},
	}
	for _, tc := range tests {
		text := tc.text + string(rune(10))
		if out := mustRedact(t, newRedactor(t), text); strings.Contains(out, tc.masked) {
			t.Errorf("Redact(%q) = %q, %q sent", text, out, tc.masked)
		}
		if out, err := newRedactor(t).File([]byte(text)); err != nil || strings.Contains(out, tc.masked) {
			t.Errorf("File(%q) = %q, %v, %q sent", text, out, err, tc.masked)
		}
	}
}

// boundedLiteral bounds every repeat of quotedLiteral: the rewrite touches
// the four literal bodies and leaves no unbounded repeat (auditor A6 on
// #604), so the continued detectors stay within chunkOverlap.
func TestBoundedLiteral(t *testing.T) {
	t.Parallel()
	if n := strings.Count(quotedLiteral, ")*"); n != 4 {
		t.Errorf("quotedLiteral has %d bodies to bound, want 4", n)
	}
	parsed, err := syntax.Parse(boundedLiteral, syntax.Perl)
	if err != nil {
		t.Fatal(err)
	}
	if e := measure(parsed); e.max >= unbounded {
		t.Errorf("boundedLiteral is unbounded: %+v", e)
	}
}

// Near misses of the #556 forms stay readable: ordinary code with those
// operators, a short value, prose or a URL, a placeholder, a lookup whose
// argument is a name, a harmless name, a heredoc of prose and a lone
// literal with no token run (#612).
func TestRedactAssignmentFormsKeeps(t *testing.T) {
	t.Parallel()
	tests := []string{
		`DECLARE @count INT = 0`,
		`DECLARE @token_type NVARCHAR(20) = 'bearer_access_token'`,
		`Dim tokenHelp As String = "Enter your token here"`,
		`tokens += " "`,
		`token_count += 1`,
		`$token .= "\n";`,
		`keyLabel ||= "Enter the key name"`,
		`token = f"Bearer {access}"`,
		`token = u8"short"`,
		`token = L"${TOKEN_VALUE}"`,
		`api_url = os.getenv("X") || "https://api.example.com/v1"`,
		`token = os.getenv("X") || "Please set a token first"`,
		`token = ready && "on"`,
		`token = os.getenv("GITHUB_ACCESS_TOKEN")`,
		`token = getToken("github_enterprise")`,
		`token = str(len(items))`,
		`key = str(index)`,
		`public_key = x ?? "abcdefghijklmnop"`,
		`msg = "a" ~ "abcdefghijklmnop"`,
		`if token ~= nil then`,
		`authHeader = token && "Bearer " + token`,
		`x = y << 2`,
		"$token_help = <<<EOT\nPlease enter the token\nEOT;",
		"token_hint = \"Enter the\" +\n    \"access token please\"",
		"api_url = \"https://\" +\n    \"api.example.com/v1/users\"",
		`if token == "a" .. "b"`,
		// #612: a lone literal the generic rule keeps after a plain "=".
		`key = f"tenant:{tenant_id}:settings"`,
		`token = String::from("Hello, world!")`,
		"$token_sql = <<<SQL\nSELECT * FROM tokens WHERE id = ?\nSQL;",
	}
	for _, text := range tests {
		text += "\n"
		if out := mustRedact(t, newRedactor(t), text); out != text {
			t.Errorf("Redact(%q) = %q, want unchanged", text, out)
		}
		if out, err := newRedactor(t).File([]byte(text)); err != nil || out != text {
			t.Errorf("File(%q) = %q, %v, want unchanged", text, out, err)
		}
	}
}

// The mixed reading takes each literal escaped when an operator or an end
// follows it that way, else raw, and stops where neither does.
func TestMixedLiterals(t *testing.T) {
	t.Parallel()
	tests := []struct {
		text string
		want []string
	}{
		{`"a` + bs + `"b" + "C:` + bs + `" + "v"`, []string{`a` + bs + `"b`, `C:` + bs, `v`}},
		{`"C:` + bs + `" & "v";`, []string{`C:` + bs, `v`}},
		{`"a" .. 'b' ~ "c"` + "\n" + `+ "d"`, []string{`a`, `b`, `c`}},
		{`"a` + bs + `" x`, nil},
		{`"a" + b`, []string{`a`}},
		{`$@"C:` + bs + `x" + "v")`, []string{`C:` + bs + `x`, `v`}},
		{``, nil},
	}
	for _, tc := range tests {
		var got []string
		for _, b := range mixedLiterals(tc.text) {
			got = append(got, tc.text[b.contentStart:b.contentEnd])
		}
		if strings.Join(got, "|") != strings.Join(tc.want, "|") || len(got) != len(tc.want) {
			t.Errorf("mixedLiterals(%q) = %q, want %q", tc.text, got, tc.want)
		}
	}
}
