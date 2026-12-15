package redact

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// concatForms are the forms a concatenation under a generic word takes:
// plain, subscript and compared (#547), under a key that names text and
// under one that names a credential (#683).
var concatForms = slices.Concat(sparedForms, lastJudgedForms, credentialForms)

// sparedForms spare every joined literal that reads as prose or a URL;
// lastJudgedForms, the subscript and comparison forms, judge the last one
// as v0.9.0 did (v0.10.0 release pentest P1). Both name text (textKey).
// Under credentialForms, whose key names a credential, no literal is
// spared (#683); "if token == " was a spared form before #683.
var (
	sparedForms     = []string{"apiBaseUrl = ", "keyLabel = ", "error_message_for_key = ", "if tokenHint == "}
	lastJudgedForms = []string{"cfg['apiLabel'] = ", "if apiErrorMessage != ", "if cfg['token_hint'] == "}
	credentialForms = []string{"if token == ", "cfg['apiKey'] = ", "if apiKey != ", "if cfg['token'] == "}
)

// Regression (#547): under a key that names text, a literal of a
// concatenation that reads as prose or a URL stays readable, by Redact
// and by File, as the vendored generic rule leaves it: every one in the
// spared forms, all but the last in the subscript and comparison forms,
// whose last literal keeps v0.9.0's verdict (v0.10.0 release pentest P1).
// last is that literal, or "" when the form reads none after a variable.
// Under a key that names a credential (#683) the last literal is judged in
// every form, and first, a literal before it with the generic shape, is
// masked too: these lines read as prose, but so does a passphrase of
// common words (cfg['token'] = "<passphrase>" + "-v2").
func TestConcatProseAndURLStayReadable(t *testing.T) {
	t.Parallel()
	values := []struct{ value, first, last string }{
		{`"Press " + "Enter to continue"`, "", "Enter to continue"},
		{`"Invalid " + "configuration value"`, "", "configuration value"},
		{`"https://" + "api.example.com/v1"`, "", "api.example.com/v1"},
		{`'https://api.example.com' + '/v1/users?page=2'`, "https://api.example.com", "/v1/users?page=2"},
		{`"Retry in " + "5 seconds, please."`, "", "5 seconds, please."},
		{`"Don't " + "use the default key-value store"`, "", "use the default key-value store"},
		{"`Error: ` + `invalid API key (expired)`", "", "invalid API key (expired)"},
		{`"https://" + host + "/oauth2/authorize"`, "", ""},
		{`"/repos/" + "owner/name/contents"`, "", "owner/name/contents"},
	}
	for _, form := range concatForms {
		judged := !slices.Contains(sparedForms, form)
		credential := slices.Contains(credentialForms, form)
		for _, v := range values {
			text := form + v.value + "\n"
			want := text
			n := 1
			if credential && v.first != "" {
				want = strings.Replace(want, v.first, "<SECRET_GENERIC_API_KEY_1>", 1)
				n++
			}
			if judged && v.last != "" {
				want = strings.Replace(want, v.last, "<SECRET_GENERIC_API_KEY_"+strconv.Itoa(n)+">", 1)
			}
			if out := mustRedact(t, newRedactor(t), text); out != want {
				t.Errorf("Redact(%q) = %q, want %q", text, out, want)
			}
			if out, err := newRedactor(t).File([]byte(text)); err != nil || out != want {
				t.Errorf("File(%q) = %q, %v, want %q", text, out, err, want)
			}
		}
	}
}

// Token shapes next to prose or in a URL stay masked in every form: a
// split token, an AWS key id split after "AK", base64 pieces with "+" and
// "/", a token in a URL's path or query, a random word of letters after
// "Bearer ", and a token in a sentence. Each is masked on main too. {v} is
// the secret.
func TestConcatTokenShapesStayMasked(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(547, 1))
	b64 := alnum + "+/"
	tests := []struct{ value, secret string }{
		{`"Bearer " + "{v}"`, fakeToken(rng, alnum, 32)},
		{`"AK" + "{v}"`, "IA" + fakeToken(rng, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567", 16)},
		{`"ab" + "{v}" + "=="`, "Zm9v" + fakeToken(rng, b64, 20) + "+Yf/" + fakeToken(rng, b64, 8)},
		{`"x" + "{v}"`, "/" + fakeToken(rng, alnum, 9) + "/" + fakeToken(rng, alnum, 9) + "+q"},
		{`"https://api.example.com/v1/" + "keys/{v}"`, fakeToken(rng, alnum, 24)},
		{`"https://api.example.com/v1/x" + "?sig={v}&page=2"`, fakeToken(rng, alnum, 24)},
		{`"Bearer " + "Token {v}"`, fakeToken(rng, letters, 24)},
		{`"x" + "use {v} now"`, fakeToken(rng, alnum, 20)},
		{`"x" + "api.{v}.example.com/v1"`, fakeToken(rng, "abcdefghijklmnopqrstuvwxyz0123456789", 16)},
		{`"x" + "{v} value"`, "configuration" + fakeToken(rng, digits, 3)},
	}
	for _, form := range concatForms {
		for _, tc := range tests {
			text := form + strings.ReplaceAll(tc.value, "{v}", tc.secret) + "\n"
			out := mustRedact(t, newRedactor(t), text)
			file, err := newRedactor(t).File([]byte(text))
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range []string{out, file} {
				if strings.Contains(o, tc.secret) {
					t.Errorf("redact(%q) = %q, want %q masked", text, o, tc.secret)
				}
			}
		}
	}
}

// A literal alone, or joined only to blank literals, is judged as main
// judged it: prose and URLs are spared only in a concatenation of two
// literals or more that are not blank (A2 and A3 on #591), so "" + "…"
// cannot unmask a value main masked. {v} is the value that stays masked.
func TestConcatSpareNeedsTwoFilledLiterals(t *testing.T) {
	t.Parallel()
	tests := []struct{ text, secret string }{
		{"cfg['apiKey'] = \"{v}\"\n", "Enter to continue"},
		{"if cfg['token'] == \"{v}\"\n", "https://api.example.com/v1"},
		{"cfg['token'] = \"{v}\"\n", "correct horse battery staple"},
		{"if apiKey != '{v}'\n", "correct horse battery staple"},
	}
	blank := []string{`"" + "{v}"`, `" " + "{v}"`, `"{v}" + ''`, `"{v}" + ""`, `" " + "{v}" + ""`, `("" . "{v}")`,
		// T5 on #591: an escape or an interpolation alone is blank too.
		`"\n" + "{v}"`, `"{v}" + "\t"`, `"\r\n" + "{v}"`, `"\x20" + "{v}"`, `" " + "{v}"`,
		`"${x}" + "{v}"`, "`${sep}` + `{v}`", `"{v}" + f"{x}"`}
	for _, form := range concatForms {
		for _, value := range blank {
			for _, secret := range []string{"correct horse battery staple", "https://api.example.com/v1"} {
				tests = append(tests, struct{ text, secret string }{form + value + "\n", secret})
			}
		}
	}
	for _, tc := range tests {
		text := strings.ReplaceAll(tc.text, "{v}", tc.secret)
		file, err := newRedactor(t).File([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		for _, out := range []string{mustRedact(t, newRedactor(t), text), file} {
			if strings.Contains(out, tc.secret) {
				t.Errorf("redact(%q) = %q, want %q masked", text, out, tc.secret)
			}
		}
	}
}

// proseOrURL edge cases: what it spares and what it must not.
func TestProseOrURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		literal string
		want    bool
	}{
		{"Enter to continue", true},
		{"configuration value", true},
		{"(optional) API key, see docs.", true},
		{"api.example.com/v1", true},
		{"https://api.example.com:8443/v2/users", true},
		{"/v2/users?sort=name&page=2", true},
		{"Bearer ${token} now", true},
		{"configuration", false},    // one word: judged as main does
		{"api.example.com", false},  // no "/": a dotted value
		{"users/settings/x", false}, // "x" alone in a long run
		{"users/settings/v2", true},
		{"taG/i03/JQ", false},                   // base64 cut short by "/"
		{"Zm9vYmFy/YmF6cXV4", false},            // base64 piece
		{"Bearer kQxZpLmWbTrQ", false},          // random letters, 12 bytes
		{"Bearer abc123def456", false},          // digits inside a word
		{"value is 1234567", false},             // number over five digits
		{"https://x.io/a1b2c3d4e5f6", false},    // token in a path
		{"https://x.io/a?k=Zx9Qm2Lw8Rp", false}, // token in a query
		{"/Ab+cd/ef", false},                    // "+" is no URL path
		{"api-v1-configuration/x", false},       // long part not of words
		{"/N89-M14_J6", false},                  // letter and number parts
		{"/063_Vas_ol", false},                  // no common word, capital
		{"a\\\"Bearer xyz\\\" b", false},        // escaped quotes
		{"", false},
		{"   ", false},
	}
	for _, tc := range tests {
		if got := proseOrURL(tc.literal); got != tc.want {
			t.Errorf("proseOrURL(%q) = %v, want %v", tc.literal, got, tc.want)
		}
	}
}

// Not one of 20,000 random tokens of each alphabet and each length from 10
// to 40 bytes is spared, alone, after "Bearer ", in a sentence, at the
// start of a path or in a URL's path, so proseOrURL spares no token shape
// the generic rule masks (#547). It also held at 200,000 per shape, which
// found the letter and number parts (N89-M14_J6) and short words
// (063_Vas_ol) longPart now refuses.
func TestProseOrURLSparesNoRandomToken(t *testing.T) {
	t.Parallel()
	skipUnderRace(t)
	wraps := []string{"{v}", "Bearer {v}", "Token {v} value", "/{v}", "https://api.example.com/v1/{v}", "/v1?id={v}"}
	seed := uint64(0)
	alphabets := append(slices.Clone(tokenAlphabets), struct{ name, alphabet string }{"base64", alnum + "+/"})
	for _, a := range alphabets {
		for n := 10; n <= 40; n++ {
			seed++
			rng := rand.New(rand.NewPCG(547, seed))
			t.Run(a.name+"/"+strconv.Itoa(n), func(t *testing.T) {
				t.Parallel()
				for i := 0; i < 20_000; i++ {
					v := fakeToken(rng, a.alphabet, n)
					for _, w := range wraps {
						if s := strings.ReplaceAll(w, "{v}", v); proseOrURL(s) {
							t.Fatalf("proseOrURL(%q) = true, want false for a random token", s)
						}
					}
				}
			})
		}
	}
}
