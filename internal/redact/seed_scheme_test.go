package redact

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// seedOrScheme takes a seed phrase and a credential after Bearer or Basic,
// and refuses prose, word lists and placeholders (#627).
func TestSeedOrScheme(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(627, 1))
	phrase := seedPhrase(rng)
	words := strings.Fields(phrase)
	tests := []struct {
		name, v string
		want    bool
	}{
		{"seed phrase", phrase, true},
		{"seed phrase of 24 words", phrase + " " + phrase, true},
		{"seed phrase with tabs and edges", " " + strings.Join(words, "\t") + " ", true},
		{"eleven words", strings.Join(words[:11], " "), false},
		{"word of nine letters", phrase + " abandoned", false},
		{"word of two letters", phrase + " of", false},
		{"capitalized word", "Abandon " + phrase, false},
		{"word with a digit", phrase + " abc1", false},
		{"seed phrase ending in a bang", phrase + "!", false},
		{"prose with a function word", "print the current value and exit with status code zero when done right", false},
		{"prose of twelve words", "the quick brown fox jumps over lazy dogs while their owner sits there", false},
		{"bearer token", "Bearer abc123def", true},
		{"bearer lowercase", "bearer a1", true},
		{"bearer with colon", "Bearer abc:def", true},
		{"basic base64", "Basic YTpi=", true},
		{"basic with digit", "Basic dXNlcjpw4", true},
		{"bearer padded", "  Bearer abc123def  ", true},
		{"bearer word", "Bearer token", false},
		{"bearer hyphenated word", "Bearer your-access-token", false},
		{"bearer uppercase token", "Bearer OWVK9", true},
		{"bearer constant", "Bearer API_TOKEN_2", false},
		{"bearer braces", "Bearer {token1}", false},
		{"bearer dollar", "Bearer ${TOKEN1}", false},
		{"bearer shell", "Bearer $TOKEN1", false},
		{"bearer angle", "Bearer <token1>", false},
		{"bearer format", "Bearer %s", false},
		{"bearer symbol", "Bearer :token1", false},
		{"basic realm", `Basic realm="api1"`, false},
		{"basic realm unquoted", "Basic realm=api1", false},
		{"raw literal end", `Bearer \`, false},
		{"escaped quote", `Bearer \"x1\"`, false},
		{"scheme alone", "Bearer", false},
		{"scheme and blank", "Bearer ", false},
		{"two words after scheme", "Bearer abc 123", false},
		{"scheme inside prose", "use Bearer abc123", false},
		{"other scheme", "Token abc123def", false},
		{"empty", "", false},
	}
	for _, tc := range tests {
		if got := seedOrScheme(tc.v); got != tc.want {
			t.Errorf("%s: seedOrScheme(%q) = %v, want %v", tc.name, tc.v, got, tc.want)
		}
	}
}

// seedOrSchemeForms put one literal, {v}, after a plain operator under a
// generic word, where the vendored generic rule reads it, and in forms the
// other generic detectors read: a subscript and a concatenation. Prose
// keeps a literal readable in the forms marked so; the others mask any
// lone literal of 10 bytes or more, as before #627, and a joined one under
// a key that names a credential (#683).
var seedOrSchemeForms = []struct {
	name, text string
	keepsProse bool
}{
	{"plain", `token = "{v}"`, true},
	{"single quotes", `api_key = '{v}'`, true},
	{"colon json", `{"apiKey": "{v}"}`, true},
	{"colon yaml", `auth: "{v}"`, true},
	{"arrow", `'access_token' => '{v}',`, true},
	{"walrus", `key := "{v}"`, true},
	{"go typed", `var token string = "{v}"`, true},
	{"dotted name", `this.credentials = "{v}";`, true},
	{"joined", `token = "{v}" + " now"`, false}, // #683: a credential key spares no joined literal
	{"joined text key", `tokenHint = "{v}" + " now"`, true},
	{"joined after", `token = " now" + "{v}"`, false},
	{"joined after text key", `tokenHint = " now" + "{v}"`, true},
	{"annotated", `token: str = "{v}"`, false},
	{"parentheses", `token = ("{v}")`, false},
	{"subscript", `cfg['token'] = "{v}"`, false},
}

// Regression (#627): a seed phrase and a scheme credential under a generic
// word are masked after a plain "=" and in every #556 form (loneForms),
// whatever their runs; prose, placeholders and a name that only looks like
// a credential stay readable. Values are built at run time.
func TestRedactSeedOrSchemeForms(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(627, 2))
	short := func() string { return fakeToken(rng, lowerAlnum, 8) + "1" }
	tests := []struct {
		name, literal string
		masked        bool
	}{
		{"seed phrase", seedPhrase(rng), true},
		{"seed phrase after blanks", "  " + seedPhrase(rng), true},
		{"bearer short token", "Bearer " + short(), true},
		{"bearer with colon", "Bearer " + short()[:4] + ":" + short()[:4], true},
		{"basic short", "Basic " + short()[:6] + "=", true},
		{"prose", "print the current value and exit with status code zero when done", false},
		{"bearer placeholder", "Bearer {token}", false},
		{"bearer word", "Bearer token", false},
	}
	forms := append([]struct{ name, text string }{}, loneForms...)
	for _, f := range seedOrSchemeForms {
		forms = append(forms, struct{ name, text string }{f.name, f.text})
	}
	for _, tc := range tests {
		for i, f := range forms {
			if !tc.masked && i >= len(loneForms) && !seedOrSchemeForms[i-len(loneForms)].keepsProse {
				continue
			}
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

// A name that only holds a generic word (token_type, author) keeps a
// short secret's literal readable, as it keeps any value (#627).
func TestRedactSeedOrSchemeHarmlessName(t *testing.T) {
	t.Parallel()
	for _, text := range []string{
		`token_type = "Bearer abc123def"`,
		`auth_scheme = "Basic YTpi="`,
		`keywords = "abandon ability absorb acid actor adapt bamboo banner cactus canal dairy dash"`,
		`description = "Bearer abc123def"`,
	} {
		if out := mustRedact(t, newRedactor(t), text+"\n"); out != text+"\n" {
			t.Errorf("Redact(%q) = %q, want it unchanged", text, out)
		}
	}
}

// Every random seed phrase and every random short credential after a
// scheme opens the gate and is masked after a plain "=" (#627).
func TestRedactSeedOrSchemeSweep(t *testing.T) {
	t.Parallel()
	draws := 200
	if raceEnabled {
		draws = 10
	}
	rng := rand.New(rand.NewPCG(627, 3))
	r := newRedactor(t)
	for i := range draws {
		literal := seedPhrase(rng)
		if i%2 == 1 {
			literal = []string{"Bearer ", "Basic "}[rng.IntN(2)] + fakeToken(rng, alnum, 1+rng.IntN(8)) + "9"
		}
		text := `api_token = "` + literal + `"` + "\n"
		if out := mustRedact(t, r, text); strings.Contains(out, literal) {
			t.Errorf("Redact(%q) = %q, want the literal masked", text, out)
		}
	}
}
