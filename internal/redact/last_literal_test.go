package redact

import (
	"strings"
	"testing"
)

// Regression (v0.10.0 release pentest P1): in the subscript and comparison
// forms the last literal of a concatenation keeps v0.9.0's verdict, so a
// passphrase of common words joined to a prefix under a generic key is
// masked again, however the run ends; the literals before it are still
// spared when they read as prose (#547, #608) under a key that names text
// (#683), a key that only looks like a
// credential stays readable, and the other forms keep their spare. secret
// is the text that must not be sent, or "" when the line must stay as it
// is.
func TestRedactLastJoinedLiteralJudged(t *testing.T) {
	t.Parallel()
	const phrase = "correct horse battery staple"
	tests := []struct{ name, text, secret string }{
		{"subscript header", `headers["X-Api-Key"] = "team-" + "` + phrase + `"`, phrase},
		{"compared subscript", `if cfg['token'] != "v2:" + "orange river cloud lamp":`, "orange river cloud lamp"},
		{"compared name", `if apiKey != "team-" + "` + phrase + `" {`, phrase},
		{"lookup compared", `if os.getenv("API_TOKEN") == "team-" + "` + phrase + `":`, phrase},
		{"subscript of three literals", `cfg['token'] = "a-" + "b-" + "` + phrase + `"`, phrase},
		{"trailing blank literal", `cfg['token'] = "team-" + "` + phrase + `" + ""`, phrase},
		{"trailing escape", `cfg['token'] = "team-" + "` + phrase + `" + "\n"`, phrase},
		// Auditor A4 on #672: punctuation after it does not hide it.
		{"trailing period", `cfg['token'] = "team-" + "` + phrase + `" + "."`, phrase},
		{"trailing dash", `cfg['token'] = "team-" + "` + phrase + `" + "-"`, phrase},
		{"compared equal, trailing period", `if cfg['token'] == "team-" + "` + phrase + `" + ".":`, phrase},
		{"compared, trailing punctuation", `if apiKey != "team-" + "` + phrase + `" + "!?" {`, phrase},
		{"last of each alternative", `cfg['token'] = "team-" + "` + phrase + `" ?? "x-" + "orange river cloud lamp"`, phrase},
		// #683: under a key that names a credential no literal is spared.
		{"prose before a short tail", `cfg['token'] = "Set the token in the config " + "now"`, "Set the token in the config"},
		// Negative cases: what stays readable. The literals before the last
		// are spared only under a key that names text (#683).
		{"text key, prose before a short tail", `cfg['token_hint'] = "Set the token in the config " + "now"`, ""},
		{"text key, prose before a short tail and a period", `cfg['token_hint'] = "Set the token in the config " + "now" + "."`, ""},
		{"harmless subscript key", `cfg['api_version'] = "team-" + "` + phrase + `"`, ""},
		{"harmless compared key", `if token_type != "team-" + "` + phrase + `" {`, ""},
		{"plain assignment keeps its spare", `const estimatedTokensNote = "Raise the cap with " + "the setting database.max_tokens."`, ""},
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
