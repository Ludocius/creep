package redact

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// Regression (#565, T8 on #559): a header, attribute or query value in
// escaped quotes inside a literal, whose own name is a credential, is
// judged with that name's rule, whatever the key the literal is under.
// {v} is the secret.
func TestRedactEscapedNamedValue(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(565, 1)), alnum, 31) + "7"
	tests := []string{
		`auth = "token=\"{v}\""`,
		`auth = "access_token=\"{v}\""`,
		`key = "X-Api-Key: \"{v}\"\r\n"`,
		`auth = "Authorization: Bearer \"{v}\"\r\n"`,
		`body = "api_key=\"{v}\""`,
		`req = "GET /?a=1&token=\"{v}\" HTTP/1.1"`,
		`log("X-Auth-Token:\"{v}\"")`,
		`auth = "Authorization: token \\\"{v}\\\""`,
		`h = "client_secret = \"{v}\";"`,
		`auth = "password=\'{v}\'"`,
		`auth = "api_key=&quot;{v}&quot;"`,
	}
	for _, tc := range tests {
		assertMasked(t, tc, strings.ReplaceAll(tc, "{v}", v)+"\n", v, nil)
	}
	// A short password is masked as the password rule masks one.
	assertMasked(t, "short password", `dsn = "password=\"hunter22\""`+"\n", "hunter22", nil)
}

// Near misses of #565 T8 stay readable: a harmless name, a short value, a
// placeholder, prose, a plain word or regex under a generic name, code
// that closes the literal, and the header and
// attribute values under names that are not credentials (T5 on #559).
func TestRedactEscapedNamedValueKeeps(t *testing.T) {
	t.Parallel()
	tests := []string{
		`auth = "token_type=\"Bearer_abcdefghij\""`,
		`auth = "api_version=\"2024-01-01-preview\""`,
		`key = "X-Api-Key: \"short\"\r\n"`,
		`auth = "token=\"${API_TOKEN}\""`,
		`auth = "Authorization: Basic \"${CREDS}\""`,
		`auth = "Authorization: Bearer \"" + token + "\""`,
		`auth = "token=\"hello world from a test\""`,
		`auth = "WWW-Authenticate: Bearer error=\"invalid_token2\"\r\n"`,
		`auth = "realm=\"api.example.com\""`,
		`key = "public_key=\"Ab3x9Ab3x9Ab3x9\""`,
		`key = "keyboard: \"Ab3x9Ab3x9Ab3x9\""`,
		`xml = "<add key=\"DbPassword\" value=\"x\"/>"`,
		`re = "<add key=\"(?:ClearText)?Password12\"/>"`,
		`auth = "token=\"mockSecretValue\""`,
		`auth = "key=\"MyConfigKeyName1\""`,
		`auth = "key: \"SomeSetting_Name2\"\r\n"`,
		`auth = "key=\"github.com/foo/bar\""`,
		`auth = "token=\"user.profile.settings2\""`,
		`auth = "api_key=\"api.example.com:8080\""`,
	}
	assertKept(t, tests)
}

// Regression (#565, T6 on #559): a value in escaped quotes before the
// last two of its literal, in a list, and a value followed by "!", "?",
// "'" or an escaped backslash, are judged with the key's rule.
func TestRedactEscapedListedValue(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(565, 2)), alnum, 31) + "7"
	tests := []string{
		`token = "\"a\" \"{v}\" \"b\""`,
		`token = "\"{v}\", \"b\""`,
		`token = "\"{v}\" \"b\" \"c\" \"d\""`,
		`apiKey := "(\"a\", \"{v}\", \"b\")"`,
		`token = "\\\"a\\\" \\\"{v}\\\" \\\"b\\\""`,
		`if token == "\"{v}\" \"b\""`,
		`token = "\"{v}\"!"`,
		`token = "\"{v}\"?"`,
		`token = "\"{v}\"'"`,
		`token = "\"{v}\"\\"`,
		`token = "\"a\"; \"{v}\"; \"b\""`,
		`token = "\"a\" | \"{v}\" | \"b\""`,
		`token = "\"a\"\n\"{v}\"\n\"b\""`,
		`token = "\"a\"\t\"{v}\"\t\"b\""`,
		`token = "\"a\" \"b\" \"{v}\";"`,
		`token = "\"a\", \"b\", \"{v}\"!"`,
	}
	for _, tc := range tests {
		assertMasked(t, tc, strings.ReplaceAll(tc, "{v}", v)+"\n", v, nil)
	}
}

// Near misses of #565 T6 and T10 stay readable: a JSON key, a quoted word
// after a word, a JSON array, an odd count of escaped quotes, a value
// followed by "]", "/" or "-", a dotted code path and a host and port.
func TestRedactEscapedListedValueKeeps(t *testing.T) {
	t.Parallel()
	tests := []string{
		`key = "{\"first_name_1\": \"x\", \"b\": \"c\"}"`,
		`key = "{\"a\": \"x\", \"last_name_22\": \"c\"}"`,
		`key = "say \"hello_world_1\" and \"x\""`,
		`key = "[\"first_name_1\", \"last_name_22\"]"`,
		`key = "\"user_settings_1\"/v1"`,
		`key = "\"user_settings_1\"-x"`,
		`token = "\"a\" \"hello world from a test\" \"b\""`,
		`key = "(\"aes128-ctr\", \"chacha20-poly1305\", \"x\")"`,
		`key = "\"MyConfigKeyName1\" \"SomeSetting_Name2\" \"b\""`,
		`key = "\"user.profile.settings2\" \"api.example.com:8080\" \"b\""`,
		`key = "say \"hello_world_1\" \"other_word_2\";"`,
	}
	assertKept(t, tests)
}

// Regression (#565, T7 on #559): an escaped JSON pair whose quotes are
// another encoding, or whose value is in plain single quotes, is judged
// as the same pair unescaped is.
func TestRedactEscapedPairEncodings(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(565, 3)), alnum, 31) + "7"
	quotes := []string{
		`&#34;`, `&#x22;`, `&#X22;`, `&#034;`, `&amp;quot;`, `&#39;`, `&apos;`, `\x27`, `\042`, `\047`, `\u{22}`,
		`\U00000022`, `\u0027`, `\\x22`, `\x{22}`, `&amp;amp;quot;`,
	}
	for _, q := range quotes {
		text := `body = "{` + q + `api_key` + q + `: ` + q + v + q + `}"` + "\n"
		assertMasked(t, q, text, v, nil)
	}
	for _, tc := range []string{`body = "{\"api_key\": '{v}'}"`, `body = "{\"password\":'{v}'}"`} {
		assertMasked(t, tc, strings.ReplaceAll(tc, "{v}", v)+"\n", v, nil)
	}
}

// Near misses of #565 T7 stay readable: a key that is not a credential, a
// short value, and code that closes the literal around a single quote.
func TestRedactEscapedPairEncodingsKeeps(t *testing.T) {
	t.Parallel()
	assertKept(t, []string{
		`body = "{&#34;name&#34;: &#34;Ab3x9Ab3x9Ab3x9&#34;}"`,
		`body = "{\u{22}api_key\u{22}: \u{22}short\u{22}}"`,
		`body = "{\"token\": '" + token + "'}"`,
		`body = "{\"name\": 'Ab3x9Ab3x9Ab3x9'}"`,
		`body = "{\042api_key\042: \042${API_KEY}\042}"`,
	})
}

// assertKept fails for each text Redact changes.
func assertKept(t *testing.T, texts []string) {
	t.Helper()
	for _, text := range texts {
		text += "\n"
		if out := mustRedact(t, newRedactor(t), text); out != text {
			t.Errorf("Redact(%q) = %q, want unchanged", text, out)
		}
	}
}

// Values main already masked under a generic word stay masked: the code
// name exemption of #565 applies only where #565 newly reads (A1 on #569).
func TestRedactEscapedGenericKeepsMainMasks(t *testing.T) {
	t.Parallel()
	tests := [][2]string{
		{`key = "\"ab1c.de2f.gh3i\""`, "ab1c.de2f.gh3i"},
		{`token = "\"Ab3x.Qz7k.Lm2Pk4x\""`, "Ab3x.Qz7k.Lm2Pk4x"},
		{`token = "\"correct.horse.battery9\""`, "correct.horse.battery9"},
		{`token = "\"a\", \"MyConfigKeyName1\""`, "MyConfigKeyName1"},
		{`token = "\"a\" \"b\" user.profile.set9"`, "user.profile.set9"},
	}
	for _, tc := range tests {
		assertMasked(t, tc[0], tc[0]+"\n", tc[1], nil)
	}
}

// Regression (#565, T2 on #569): an escaped newline or tab around a JSON
// pair's ":" in a literal does not hide its value.
func TestRedactEscapedPairPrettyPrinted(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(565, 4)), alnum, 31) + "7"
	for _, tc := range []string{
		`body = "{\n\t\"api_key\":\n\t\"{v}\"\n}"`,
		`body = "{\n  \"token\"\t:\t\"{v}\"\n}"`,
		`body = "{\\n\\t\\\"password\\\": \\\"{v}\\\"}"`,
	} {
		assertMasked(t, tc, strings.ReplaceAll(tc, "{v}", v)+"\n", v, nil)
	}
}
