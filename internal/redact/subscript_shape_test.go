package redact

import (
	"math/rand/v2"
	"strings"
	"testing"
)

const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"

// Regression (weekly fuzz run, FuzzScanSendsNoSecret): a random value made
// only of letters is masked through every subscript form, by Redact and by
// File, as the generic rule masks it in apiKey = "…". {v} is the secret.
func TestRedactSubscriptLetterOnlyValue(t *testing.T) {
	t.Parallel()
	v := fakeToken(rand.New(rand.NewPCG(191, 64)), letters, 32)
	tests := []struct{ name, text string }{
		{"go map double quotes", "func init() { cfg[\"apiKey\"] = \"{v}\" }\n"},
		{"python single quotes", "cfg['api_key'] = '{v}'\n"},
		{"ruby symbol", "config[:token] = '{v}'\n"},
		{"nested key first", "cfg['api_key']['prod'] = '{v}'\n"},
		{"nested key last", "cfg['prod']['token'] = '{v}'\n"},
		{"ruby or-assign", "ENV['API_TOKEN'] ||= \"{v}\"\n"},
		{"ts nullish assign", "opts['accessToken'] ??= `{v}`;\n"},
		{"go define", "m[\"authToken\"] := \"{v}\"\n"},
		{"bearer prefix", "headers['Authorization'] = 'Bearer {v}'\n"},
		{"bare value", "settings['token'] = {v};\n"},
		{"bare value or-assign", "ENV['API_KEY'] ||= {v}\n"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			text := strings.ReplaceAll(tc.text, "{v}", v)
			out := mustRedact(t, newRedactor(t), text)
			if strings.Contains(out, v) || !strings.Contains(out, "<SECRET_") {
				t.Errorf("Redact(%q) = %q, want the value masked", text, out)
			}
			file, err := newRedactor(t).File([]byte(text))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(file, v) {
				t.Errorf("File(%q) = %q, want the value masked", text, file)
			}
		})
	}
}

// The subscript detectors judge a value as the generic rule judges it in
// the plain form: masked in one form iff masked in the other. Plain words
// under 10 characters, placeholders and dotted references stay readable in
// both; any other value of 10 characters or more is masked in both.
func TestSubscriptShapeMatchesGenericRule(t *testing.T) {
	t.Parallel()
	random := fakeToken(rand.New(rand.NewPCG(7, 8)), letters, 24)
	tests := []struct {
		value string
		mask  bool
	}{
		{random, true},
		{"production_value", true},
		{"some.dotted.word", true},
		{"Xk9fQ2mZp7Lw", true},
		{"enabled", false},
		{"changeme", false},
		{"settings.AUTH_HEADER", false},
		{"${API_TOKEN}", false},
		{"", false},
	}
	forms := []struct{ subscript, plain string }{
		{"cfg[\"apiKey\"] = \"{v}\"\n", "apiKey = \"{v}\"\n"},
		{"cfg['token'] = '{v}'\n", "token = '{v}'\n"},
		{"config[:api_key] = '{v}'\n", "api_key = '{v}'\n"},
	}
	for _, tc := range tests {
		for _, f := range forms {
			sub := strings.ReplaceAll(f.subscript, "{v}", tc.value)
			plain := strings.ReplaceAll(f.plain, "{v}", tc.value)
			gotSub := mustRedact(t, newRedactor(t), sub) != sub
			gotPlain := mustRedact(t, newRedactor(t), plain) != plain
			if gotSub != tc.mask || gotPlain != tc.mask {
				t.Errorf("value %q: subscript masked %v, plain masked %v, want %v", tc.value, gotSub, gotPlain, tc.mask)
			}
		}
	}
}

// Near misses: the generic rule's own exemptions still hold through a
// subscript. A word compared is a name being tested, a dotted reference
// reads a value, a short word is no key, and a harmless key names none.
func TestRedactSubscriptKeepsWords(t *testing.T) {
	t.Parallel()
	tests := []string{
		"cfg['token'] = 'enabled'\n",
		"opts['apiKey'] ??= 'disabled'\n",
		"headers['Authorization'] = 'settings.AUTH_HEADER'\n",
		"headers['Authorization'] = settings.AUTH_HEADER\n",
		"if cfg['api_key'] == 'production_value':\n",
		"if (cfg['apiKey'] !== 'constructorName') {}\n",
		"if os.getenv('API_TOKEN') != 'not_configured':\n",
		"if token != 'production_value':\n",
		"cfg['token_type'] = 'BearerTokenType'\n",
		"cfg['api_version'] = 'preview_release'\n",
	}
	for _, text := range tests {
		if out := mustRedact(t, newRedactor(t), text); out != text {
			t.Errorf("Redact(%q) = %q, want unchanged", text, out)
		}
	}
}
