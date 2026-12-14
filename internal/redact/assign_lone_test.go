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

// Regression (#612): a lone literal in an assignment form with no run of
// 10 bytes or more between blanks and interpolations is sent, as the
// vendored generic rule sends it after a plain "=", only when one of its
// runs holds code punctuation (the issue's rows). Short runs and nothing
// else stay masked as before #612 (auditor A1 on #625), and a token is
// masked in every form, even with characters the rule's value classes
// leave out. Values are built at run time.
func TestRedactLoneLiteralVerdict(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(612, 1))
	v := fakeToken(rng, alnum, 23) + "7"
	short := func() string { return fakeToken(rng, lowerAlnum, 8) + "1" }
	phrase := seedPhrase(rng)
	tests := []struct {
		name, literal string
		masked        bool
	}{
		{"issue interpolation", "tenant:{tenant_id}:settings", false},
		{"issue prose", "Hello, world!", false},
		{"issue sql", "SELECT * FROM tokens WHERE id = ?", false},
		{"short runs with code punctuation", "a1b2c3d; f5g6h7i", false},
		// Auditor A1 on #625: short runs and nothing else, masked on main.
		{"seed phrase", phrase, true},
		{"bearer short token", "Bearer " + short(), true},
		{"dollar interpolations", "${A}" + short() + "${B}" + short(), true},
		{"nine byte runs", short() + " " + short(), true},
		{"short runs beyond ascii", "contraseña " + short(), true},
		// A scheme credential is masked whatever its runs (#627).
		{"bearer with colon", "Bearer " + short()[:4] + ":" + short()[:4], true},
		// Documented residual (limits.go): code punctuation in a run sends
		// a literal of short runs, as after a plain "=".
		{"residual seed phrase with bang", phrase + "!", false},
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

// seedPhrase is 12 short words chosen at random.
func seedPhrase(rng *rand.Rand) string {
	words := strings.Fields("abandon ability absorb acid actor adapt bamboo banner cactus canal dairy " +
		"dash eager echo fabric fancy gadget galaxy habit hammer icon idle jacket jaguar")
	out := make([]string, 12)
	for i := range out {
		out[i] = words[rng.IntN(len(words))]
	}
	return strings.Join(out, " ")
}

// loneShape keeps the verdict of a literal of short runs unless a run holds
// code punctuation, an ASCII character outside the generic rule's value
// classes.
func TestLoneShape(t *testing.T) {
	t.Parallel()
	tests := []struct {
		v    string
		want bool
	}{
		{"", true},
		{"abcdefghij", true},
		{"ab:cdefghij", true},
		{"abc def ghi", true},
		{"ab+c d/ef g=h i-j k.l m_n", true},
		{"señor año", true},
		{"abc def!", false},
		{"Hello, world!", false},
		{"tenant:{tenant_id}:settings", false},
		{"SELECT * FROM t", false},
		{"a(b) c", false},
		{"{a}:{b}", false},
		{"${a}${b}", true},
	}
	for _, tc := range tests {
		if got := loneShape(tc.v); got != tc.want {
			t.Errorf("loneShape(%q) = %v, want %v", tc.v, got, tc.want)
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
