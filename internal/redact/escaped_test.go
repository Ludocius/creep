package redact

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// Regression (#553): a single literal with an escaped quote after a
// credential key hides nothing before its first escape, after its last
// one, or between its last two when only filler follows, in the plain,
// subscript and compare forms, whatever quote is escaped (A1, A2 and T4 on
// #559). {v} is the secret.
func TestRedactEscapedLiteral(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(553, 1)), alnum, 31) + "7"
	forms := []string{
		"token = ", "apiKey := ", "AUTH_TOKEN=", `  "api_key": `, "access_key => ", "var authToken string = ",
		"$token = ", "TOKEN ||= ", "if apiKey == ", "if token === ", "if token != ",
		"cfg['token'] = ", `headers["X-Api-Key"] = `, "if cfg['apiKey'] != ", `if os.getenv("API_TOKEN") == `,
	}
	values := []string{
		`"a\"b{v}"`, `"\"{v}\""`, `"\"a\" {v}"`, `"a\\\"{v}"`, `'a\'b{v}'`, `'\'{v}\''`,
		"`a\\`b{v}`", "`\\`{v}\\``", `b"\"{v}\""`, `"\"{v}\"";`, `"\"{v}\"")`,
		`"\"{v}\";"`, `"\"{v}\" "`, `"\"{v}\"\n"`, `"x \"{v}\""`, `"\\\"{v}\\\""`, `"{v}\"x"`,
		`'\"{v}\"'`, `"\'{v}\'"`, `"a\'{v}"`, "`\\\"{v}\\\"`", `"\"a\", \"{v}\")"`,
	}
	for _, form := range forms {
		for _, value := range values {
			text := form + strings.ReplaceAll(value, "{v}", v) + "\n"
			assertMasked(t, form, text, v, nil)
		}
	}
}

// Near misses of #553 stay readable: an HTTP request, a header or
// attribute value (after "=" or ":", T5 on #559), a quoted word in a
// statement, a JSON body, prose or a short part after the last escape, a
// placeholder, a plain word compared, a harmless name, and a key word that
// names nothing assigned.
func TestRedactEscapedLiteralKeeps(t *testing.T) {
	t.Parallel()
	tests := []string{
		`auth = "POST /login HTTP/1.1\r\nHost: \"api.example.com\"\r\n\r\n"`,
		`auth = "realm=\"api.example.com\""`,
		`key = "Content-Type: \"application/json\"\r\n"`,
		`key = "name=\"upload_file_2024.txt\"\r\n"`,
		`auth = "WWW-Authenticate: Bearer error=\"invalid_token2\"\r\n"`,
		`key = "SELECT a FROM t WHERE c = \"column_name_1\";"`,
		`key = "path \"/usr/local/bin/creep\";"`,
		`key = "realm=\\\"api.example.com\\\""`,
		`auth = "Content-Disposition: form-data; name=\"file\"\r\n\r\n"`,
		`auth = "POST /login HTTP/1.1\r\nHost: api.example.com\r\n\r\n{\"a\": 1}"`,
		`key = "{\"id\": \"Ab3x9Ab3x9Ab3x9\"}"`,
		`key = "<a href=\"Ab3x9Ab3x9Ab3x9\">"`,
		`token = "Bearer \"x\""`,
		`token = "\"hello world\";"`,
		`token = "\"short\"\n"`,
		`token = '\"${API_TOKEN}\"'`,
		`auth = "GET / HTTP/1.1\r\nAuthorization: Basic \"x\"\r\nAccept: application/json"`,
		`key = "{\"name\": \"value\", \"count\": 1234567890}"`,
		`key = "{\"name\": \"value\", \"items\": [1, 2, 3, 4, 5]}"`,
		`token = "\"hello world from a test\""`,
		`token = "say \"hi\" to everyone here"`,
		`token = "a\"bcd"`,
		`apiKey = "\"${API_KEY_FROM_ENV}\""`,
		`token = "\"{{ token_template }}\""`,
		`if token == "\"constructor\""`,
		`public_key = "\"Ab3x9Ab3x9Ab3x9\""`,
		`token_type = "a\"Ab3x9Ab3x9Ab3x9"`,
		`name = "\"Ab3x9Ab3x9Ab3x9\""`,
		`if key in d: x = "\"Ab3x9Ab3x9Ab3x9\""`,
	}
	for _, text := range tests {
		text += "\n"
		if out := mustRedact(t, newRedactor(t), text); out != text {
			t.Errorf("Redact(%q) = %q, want unchanged", text, out)
		}
	}
}

// Regression (#554): a credential key inside a literal whose quotes are
// escaped (JSON in a string) hides its value, whatever quotes the literal,
// in several languages, singly or doubly escaped.
func TestRedactEscapedJSONPair(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(554, 1)), alnum, 31) + "7"
	tests := []string{
		`body = "{\"api_key\": \"{v}\"}"`,
		`String body = "{\"user\":\"x\",\"apiKey\":\"{v}\"}";`,
		`var json = @"{""a"":1}" + "{\"auth_token\": \"{v}\"}";`,
		`body := "{\"access_token\":\"{v}\",\"expires_in\":3600}"`,
		`payload = '{\"api_key\": \"{v}\"}'`,
		"const body = `{\\\"token\\\": \\\"{v}\\\"}`",
		`$body = '{\'api_key\': \'{v}\'}';`,
		`nested = "{\"data\": \"{\\\"api_key\\\": \\\"{v}\\\"}\"}"`,
		`req.body = "{\"client_secret\": \"{v}\"}"`,
		`assert resp == "{\"password\":\"{v}\"}"`,
		`log("{\"credentials\": \"{v}\"}")`,
		`body = "{\"api_key\": \'{v}\'}"`,
		`body = "{\x22api_key\x22: \x22{v}\x22}"`,
		`body = "{\u0022token\u0022:\u0022{v}\u0022}"`,
		`<div data-x="{&quot;api_key&quot;: &quot;{v}&quot;}">`,
		`body = "{\"auth_token\": \"{v}\", \"user\": \"it's\"}"`,
	}
	for _, tc := range tests {
		text := strings.ReplaceAll(tc, "{v}", v) + "\n"
		assertMasked(t, tc, text, v, nil)
	}
	// A short password is masked as the password rule masks one.
	assertMasked(t, "short password", `body = "{\"password\": \"hunter22\"}"`+"\n", "hunter22", nil)
}

// Near misses of #554 stay readable: a key that is not a credential, a
// short or placeholder value, and a pair that is not a key and value.
func TestRedactEscapedJSONPairKeeps(t *testing.T) {
	t.Parallel()
	tests := []string{
		`body = "{\"name\": \"Ab3x9Ab3x9Ab3x9\"}"`,
		`body = "{\"api_key\": \"short\"}"`,
		`body = "{\"api_key\": \"${API_KEY}\"}"`,
		`body = "{\"password\": \"${DB_PASSWORD}\"}"`,
		`msg = "the \"api_key\" field, \"Ab3x9Ab3x9Ab3x9\""`,
		`body = "{\x22name\x22: \x22Ab3x9Ab3x9Ab3x9\x22}"`,
		`<div data-x="{&quot;api_key&quot;: &quot;short&quot;}">`,
		`body := "{\"access_token\":\"" + token + "\"}"`,
		`body := "{\"SecretAccessKey\": \"" + strings.Repeat("a", 41) + "\"}"`,
	}
	for _, text := range tests {
		text += "\n"
		if out := mustRedact(t, newRedactor(t), text); out != text {
			t.Errorf("Redact(%q) = %q, want unchanged", text, out)
		}
	}
}

// An escaped pair is masked exactly when the same pair unescaped is: the
// key's rule judges the value, no stricter and no looser.
func TestEscapedPairMatchesPlainJSON(t *testing.T) {
	t.Parallel()
	keys := []string{
		"api_key", "token", "password", "client_secret", "exploit_cmd_secret_field", "token_type", "public_key",
		"api_version", "name",
	}
	values := []string{
		"Ab3x9Ab3x9Ab3x9", "short", "hunter22", "rm -rf /", "${API_KEY}", "abcdefghijklmno", "2024-01-01-preview",
		"Bearer-abcdefghij", "${DB_PASSWORD}",
	}
	for _, key := range keys {
		for _, value := range values {
			plain := mustRedact(t, newRedactor(t), `{"`+key+`": "`+value+`"}`+"\n")
			escaped := mustRedact(t, newRedactor(t), `body = "{\"`+key+`\": \"`+value+`\"}"`+"\n")
			if strings.Contains(plain, value) != strings.Contains(escaped, value) {
				t.Errorf("%s: %s, plain %q, escaped %q: want the same verdict", key, value, plain, escaped)
			}
		}
	}
}

// A token masked after an escaped quote is remembered alone, without the
// quotes or blanks around it, so a later fragment that holds it bare is
// masked too, in every form (fuzz finding on #553).
func TestEscapedTokenRememberedAlone(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(553, 2)), alnum, 15) + "7"
	forms := []string{
		`token = "a\"{v}"`, `auth_token = "\"a\" {v}"`, `apiKey = "\"{v}\""`, `cfg['token'] = "\"{v}\""`,
		`if token != "\"{v}\""`, `if cfg['token'] == '\'{v}\''`, `token = "ab" + "\"{v}\""`,
		`password = "\"{v}\""`, `creds['password'] = "a\" {v}"`, `body = "{\"api_key\": \"{v}\"}"`,
		`token = "\"{v}\";"`, `token = "{v}\"x"`, `token = "\\\"{v}\\\""`, `cfg['token'] = '\"{v}\" '`,
	}
	for _, form := range forms {
		r := newRedactor(t)
		first := mustRedact(t, r, strings.ReplaceAll(form, "{v}", v)+"\n")
		if strings.Contains(first, v) {
			t.Errorf("%s: %q, want the value masked", form, first)
		}
		if later := mustRedact(t, r, "x := "+v+"\n"); strings.Contains(later, v) {
			t.Errorf("%s: later fragment %q, want the remembered value masked", form, later)
		}
	}
}

// escapedShapes repeat the #553 and #554 forms on one line, so every match
// reads further literals and pairs.
var escapedShapes = map[string]string{
	"escaped tails": `token = "a\"Ab3x9Ab3x9" + apiKey == "\"Ab3x9Ab3x9\"" + token = "\"x\" ` + "`a\\`b` ",
	"escaped pairs": `{\"api_key\": \"Ab3x9Ab3x9\", \"password\":\"x\", \"token\": \\\"`,
	"open escapes":  `token = "\"\"\"\" auth\": \"`,
	"quote forms":   `{&quot;api_key&quot;: &quot;Ab3x9Ab3x9&quot;, \x22token\x22:\x22x\u0022, token = "\\\"a\\\";" `,
	// Named values, lists and other quote encodings (#565).
	"named values": `token=\"Ab3x9Ab3x9\" X-Api-Key: Bearer \"x\" api_key = &#34;`,
	"listed parts": `token = "\"a\" \"Ab3x9Ab3x9\" \"b\" \"c\"!" `,
	"more quotes":  `{&#x22;token&#x22;: &amp;quot;x&amp;quot;, \u{22}api_key\u{22}:'Ab3x9Ab3x9', \042token\042: \U00000022`,
}

// The escaped forms stay linear: each doubling of the text, 16, 32 and
// 64 KiB, takes about twice as long. The slack keeps noisy runners green.
func TestEscapedFormsAreLinear(t *testing.T) {
	skipUnderRace(t)
	if testing.Short() {
		t.Skip("slow")
	}
	const maxRatio = 5
	r := newRedactor(t)
	for name, unit := range escapedShapes {
		prev := time.Duration(0)
		for _, size := range []int{16 << 10, 32 << 10, MaxInputBytes} {
			d := minRedactTime(t, r, strings.Repeat(unit, size/len(unit)))
			t.Logf("%s: %d KiB in %s", name, size>>10, d)
			if ratio := float64(d) / float64(max(prev, time.Millisecond)); prev > 0 && ratio > maxRatio {
				t.Errorf("%s: %d KiB took %s after %s: ratio %.1f over %d", name, size>>10, d, prev, ratio, maxRatio)
			}
			prev = d
		}
	}
}
