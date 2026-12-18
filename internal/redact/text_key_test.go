package redact

import (
	"strings"
	"testing"
)

// Regression (#683, from #672 A5): under a key that names a credential, a
// passphrase of common words is masked wherever it stands in a joined
// run, not only as its last literal, in every form the generic detectors
// read: plain, typed, subscript, compared, lookup compared, compound,
// continued and fallback. Under a key that names text (a message, label,
// note or URL) the prose stays readable as before (#547, #608, #631).
// secret is the text that must not be sent, or "" when the line must stay
// as it is.
func TestRedactJoinedPassphraseUnderCredentialKey(t *testing.T) {
	t.Parallel()
	const phrase = "correct horse battery staple"
	tests := []struct{ name, text, secret string }{
		// The issue's two lines.
		{"subscript, first literal", `cfg['token'] = "` + phrase + `" + "-v2"`, phrase},
		{"plain, last literal", `apiKey = "team-" + "` + phrase + `"`, phrase},
		// Every other form, first and middle literals.
		{"plain, first literal", `apiKey = "` + phrase + `" + "-v2"`, phrase},
		{"plain, middle literal", `token = "a-" + "` + phrase + `" + "-v2"`, phrase},
		{"typed", `token: str = "` + phrase + `" + "-v2"`, phrase},
		{"go typed", `var apiKey string = "` + phrase + `" + "-v2"`, phrase},
		{"in parentheses", `token = ("` + phrase + `" + "-v2")`, phrase},
		{"json key", `"apiKey": "` + phrase + `" + "-v2"`, phrase},
		{"compared", `if apiKey != "` + phrase + `" + "-v2" {`, phrase},
		{"compared equal", `if token == "` + phrase + `" + "-v2":`, phrase},
		{"lookup compared", `if os.getenv("API_TOKEN") == "` + phrase + `" + "-v2":`, phrase},
		{"compound", `$token .= '` + phrase + `' . '-v2';`, phrase},
		{"continued", "apiKey = \"" + phrase + "\" +\n\t\"-v2\"", phrase},
		{"fallback", `apiKey = os.getenv("X") || "` + phrase + `" + "-v2"`, phrase},
		{"dotted name", `self.config.apiKey = "` + phrase + `" + "-v2"`, phrase},
		{"credential key after a text key", `cfg['api_url']['token'] = "` + phrase + `" + "-v2"`, phrase},
		{"text word in the object only", `messages.token = "` + phrase + `" + "-v2"`, phrase},
		{"compared name read back", `if xApiToken != "` + phrase + `" + "-v2" {`, phrase},
		{"name longer than the read back", `if Message` + strings.Repeat("a", 2*maxNameBack) + `Token != "` + phrase + `" + "-v2" {`, phrase},
		// Auditor A1 on #698: a text word before the credential word only
		// qualifies it; the name still names the credential.
		{"text word before, snake", `link_token = "` + phrase + `" + "-v2"`, phrase},
		{"text word before, capitals", `LINK_TOKEN = "team-" + "` + phrase + `"`, phrase},
		{"text word before, subscript", `cfg['link_token'] = "` + phrase + `" + "-v2"`, phrase},
		{"text word before, camel", `urlSigningKey = "` + phrase + `" + "-v2"`, phrase},
		{"text word before, long", `ERROR_REPORTING_API_KEY = "` + phrase + `" + "-v2"`, phrase},
		{"text word before, msg", `msgToken = "` + phrase + `" + "-v2"`, phrase},
		{"text word before, docs", `docsApiKey = "` + phrase + `" + "-v2"`, phrase},
		{"text word before, compared", `if commentKey == "` + phrase + `" + "-v2":`, phrase},
		{"text is no text word", `TEXT_API_KEY = "` + phrase + `" + "-v2"`, phrase},
		{"text after the credential", `tokenText = "` + phrase + `" + "-v2"`, phrase},
		// Auditor A2 on #698: a text word after "for" or "of" is what the
		// credential is for, not the name's head.
		{"key for a url", `key_for_url = "` + phrase + `" + "-v2"`, phrase},
		{"token for docs", `token_for_docs = "team-" + "` + phrase + `"`, phrase},
		{"api key for help", `cfg['api_key_for_help'] = "` + phrase + `" + "-v2"`, phrase},
		{"token of a message", `if token_of_message != "` + phrase + `" + "-v2" {`, phrase},
		// Negative cases: under a key that names text, prose stays readable.
		{"message key", `error_message_for_key = "Invalid " + "configuration value"`, ""},
		{"label key", `keyLabel = "Press " + "Enter to continue"`, ""},
		{"url key", `apiBaseUrl = "https://" + "api.example.com/v1"`, ""},
		{"note key", `const estimatedTokensNote = "Raise the cap with " + "the setting database.max_tokens."`, ""},
		{"compared message key", `if apiErrorMessage != "Invalid configuration value " + "now" {`, ""},
		{"capitals", `API_TOKEN_HELP = "Set it in " + "the config file first"`, ""},
		{"subscript label key", `cfg['token_label'] = "Press Enter to continue " + "now"`, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			text := tc.text + "\n"
			file, err := newRedactor(t).File([]byte(text))
			if err != nil {
				t.Fatal(err)
			}
			for _, out := range []string{mustRedact(t, newRedactor(t), text), file} {
				switch {
				case tc.secret == "" && out != text:
					t.Errorf("redact(%q) = %q, want it unchanged", text, out)
				case tc.secret != "" && strings.Contains(out, tc.secret):
					t.Errorf("redact(%q) = %q, want %q masked", text, out, tc.secret)
				}
			}
		})
	}
}

// textKey edge cases (#683, auditor A1 on #698): a key names text only
// when every name that holds a credential word names text, a text word
// after its last credential word and before any "for" or "of", and one
// does.
func TestTextKey(t *testing.T) {
	t.Parallel()
	tests := []struct {
		prefix string
		want   bool
	}{
		{"keyLabel = ", true},
		{"error_message_for_key = ", true},
		{"apiBaseUrl = ", true},
		{"estimatedTokensNote = ", true},
		{"API_TOKEN_ERRORS = ", true},
		{"['token_hint'] = ", true},
		{"token = ", false},
		{"apiKey != ", false},
		{"['token'] = ", false},
		{"cfg['api_url']['token'] = ", false},
		{"cfg['token']['label'] = ", false},
		{"messages.token = ", false},
		{"token: str = ", false},
		{"apiKey = os.getenv(\"HELP\") || ", false},
		{"tokenizerMessage = ", true},
		{"secretValue = ", false},
		{"Messagetoken = ", false},
		{"link_token = ", false},
		{"urlSigningKey = ", false},
		{"msgToken = ", false},
		{"ERROR_REPORTING_API_KEY = ", false},
		{"apiKeyText = ", false},
		{"apiErrorMessage != ", true},
		{"API_TOKEN_HELP = ", true},
		{"message_of_token = ", true},
		{"message_to_token = ", false},
		{"error_message_for = ", false},
		{"key_for_url = ", false},
		{"token_for_docs = ", false},
		{"api_key_for_help = ", false},
		{"token_of_message = ", false},
		{"tokenForHelp = ", false},
		{"help_for_token_of_url = ", true},
		{"helpTokenNote = ", true},
		{"", false},
		{" = ", false},
		{"message = ", false},
	}
	for _, tc := range tests {
		if got := textKey(tc.prefix); got != tc.want {
			t.Errorf("textKey(%q) = %v, want %v", tc.prefix, got, tc.want)
		}
	}
}

// nameStart reads back over a name's characters only, and no further than
// maxNameBack bytes.
func TestNameStart(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 3*maxNameBack)
	tests := []struct {
		text string
		end  int
		want int
	}{
		{"if apiKey != ", 6, 3},
		{"apiKey", 0, 0},
		{"x = apiKey", 4, 4},
		{"self.config.apiKey", 12, 0},
		{long + "Key", len(long), len(long) - maxNameBack},
	}
	for _, tc := range tests {
		if got := nameStart(tc.text, tc.end); got != tc.want {
			t.Errorf("nameStart(%q, %d) = %d, want %d", tc.text, tc.end, got, tc.want)
		}
	}
}
