package redact

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// loneForms put one literal, {v}, in each #556 form under a generic word:
// a prefix, a conversion call, a fallback, a compound assignment, a
// declaration, a heredoc's first line and a continued line.
var loneForms = []struct{ name, text string }{
	{"prefix", `token = f"{v}"`},
	{"wide prefix", `token = L"{v}"`},
	{"wrap", `token = String::from("{v}")`},
	{"wrap str", `api_key = str("{v}")`},
	{"fallback", `token = os.getenv("X") || "{v}"`},
	{"compound", `token += "{v}"`},
	{"declaration", `Dim token As String = "{v}"`},
	{"subscript wrap", `cfg['token'] = str("{v}")`},
	{"heredoc", "$token_sql = <<<SQL\n{v}\nSQL;"},
	{"continued", "token =\n    + \"{v}\""},
}

// Regression (#612): a lone literal in an assignment form is judged as the
// vendored generic rule judges it after a plain "=": one with no run of 10
// bytes or more between blanks and interpolations is code (the issue's
// rows), and a token is masked in every form, even with characters the
// rule's value class leaves out. {v} in a literal is the secret.
func TestRedactLoneLiteralVerdict(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(612, 1)), alnum, 23) + "7"
	tests := []struct {
		name, literal string
		masked        bool
	}{
		{"issue interpolation", "tenant:{tenant_id}:settings", false},
		{"issue prose", "Hello, world!", false},
		{"issue sql", "SELECT * FROM tokens WHERE id = ?", false},
		{"nine byte runs", "abcdefghi abcdefghi", false},
		{"dollar interpolations", "${a}abcdefghi${b}abcdefghi", false},
		{"token", v, true},
		{"token with plus and slash", "+" + v[:12] + "/" + v[12:], true},
		{"token with colon and bang", v[:8] + ":" + v[8:16] + "!" + v[16:], true},
		{"token after interpolation", "sk_{env}_" + v, true},
		{"token in a sentence", "use " + v + " now", true},
		{"ten byte run", "a1b2c3d4e5", true},
	}
	for _, tc := range tests {
		for _, f := range loneForms {
			text := strings.ReplaceAll(f.text, "{v}", tc.literal) + "\n"
			out, err := newRedactor(t).File([]byte(text))
			if err != nil {
				t.Fatalf("%s/%s: File: %v", tc.name, f.name, err)
			}
			if got := !strings.Contains(out, tc.literal); got != tc.masked {
				t.Errorf("%s/%s: File(%q) = %q, masked %v, want %v", tc.name, f.name, text, out, got, tc.masked)
			}
		}
	}
}

// The issue's rows stay readable after a plain "=" too, so a lone literal
// gets the same verdict in each form as in its plain twin there (#612).
func TestLoneLiteralMatchesPlainTwin(t *testing.T) {
	t.Parallel()
	for _, literal := range []string{"tenant:{tenant_id}:settings", "Hello, world!", "SELECT * FROM tokens WHERE id = ?"} {
		text := `token = "` + literal + `"` + "\n"
		if out := mustRedact(t, newRedactor(t), text); out != text {
			t.Errorf("Redact(%q) = %q, the plain twin is masked", text, out)
		}
	}
}

// tokenRun finds a run of 10 bytes or more between blanks and
// interpolations, and a random token of any shape #578 measured is one.
func TestTokenRun(t *testing.T) {
	t.Parallel()
	tests := []struct {
		v    string
		want bool
	}{
		{"", false},
		{"abcdefghi", false},
		{"abcdefghij", true},
		{"abcde fghij", false},
		{"abcde\tfghijklmnop", true},
		{"tenant:{tenant_id}:settings", false},
		{"tenant:{x}:settings1", true},
		{"${HOME}/abcdefgh", false},
		{"${HOME}/abcdefghi", true},
		{"{a}{b}{c}", false},
		{"Hello, world!", false},
	}
	for _, tc := range tests {
		if got := tokenRun(tc.v); got != tc.want {
			t.Errorf("tokenRun(%q) = %v, want %v", tc.v, got, tc.want)
		}
	}
	rng := rand.New(rand.NewPCG(612, 2))
	for _, a := range tokenAlphabets {
		for n := 10; n <= 40; n++ {
			if v := fakeToken(rng, a.alphabet, n); !tokenRun(v) {
				t.Errorf("tokenRun(%q) = false for a random %s token", v, a.name)
			}
		}
	}
}
