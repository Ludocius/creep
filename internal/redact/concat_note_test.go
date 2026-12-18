package redact

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// noteHead and noteTail are report.estimatedTokensNote's first two
// literals (#608).
const (
	noteHead = "Token counts are as the model reported them, except where marked estimated: "
	noteTail = "a model CLI reports none, so creep charges budget.max_tokens one token per byte sent and received "
)

// joinedForms join {a} and {b} under a generic word in each form whose
// joined literals the generic detectors spare: on one line, continued on
// the next line, a compound assignment, a subscript, a comparison and a
// lookup compared, under a key that names text (textKey, #683).
// lastJudged marks the subscript and comparison forms, which judge the
// last literal as v0.9.0 did (v0.10.0 release pentest P1). credential
// marks the same forms under a key that names a credential, where no
// literal is spared (#683): they were spared forms before.
var joinedForms = []struct {
	name, text             string
	lastJudged, credential bool
}{
	{"one line", `const estimatedTokensNote = "{a}" + "{b}"`, false, false},
	{"continued", "const estimatedTokensNote = \"{a}\" +\n\t\"{b}\"", false, false},
	{"continued before", "tokenNote = \"{a}\"\n\t+ \"{b}\"", false, false},
	{"compound", "$tokenHelp .= '{a}' . '{b}';", false, false},
	{"subscript", `cfg["token_note"] = "{a}" + "{b}"`, true, false},
	{"compared", `tokenMessage != "{a}" + "{b}"`, true, false},
	{"lookup", `os.environ["API_TOKEN_HELP"] == "{a}" + "{b}"`, true, false},
	{"credential continued before", "token = \"{a}\"\n\t+ \"{b}\"", false, true},
	{"credential compound", "$token .= '{a}' . '{b}';", false, true},
	{"credential subscript", `cfg["token"] = "{a}" + "{b}"`, true, true},
	{"credential compared", `token != "{a}" + "{b}"`, true, true},
	{"credential lookup", `os.environ["API_TOKEN"] == "{a}" + "{b}"`, true, true},
}

// Regression (#608): a note of prose, a function word that proseWord
// refuses (except) and a dotted config name (database.max_tokens), joined
// to another literal under a key that names text, stays readable in
// every form, but for the last literal in the subscript and comparison
// forms (v0.10.0 release pentest P1); a token beside it, a lone literal
// and a password word stay masked. Under a key that names a credential
// the note is masked (#683): a passphrase of common words reads as one.
// Tokens are built at run time.
func TestRedactJoinedNote(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(608, 1))
	v := fakeToken(rng, alnum, 23) + "7"
	word := fakeToken(rng, "abcdefghijklmnopqrstuvwxyz", 12)
	tests := []struct {
		name, a, b string
		masked     []string // the literals that must not be sent
	}{
		{"note of common words", noteHead, "a model CLI reports none, so creep charges database.max_tokens per byte", nil},
		{"function words", "Work through the list, ", "except the last one, though.", nil},
		{"config name at the end", "Raise the cap with ", "the setting database.max_tokens.", nil},
		{"credential config name", "Set it in ", "(server.api_token) first", nil},
		{"token after the note", noteHead, noteTail + v, []string{v}},
		{"token after a function word", "except ", v, []string{v}},
		{"token beside a config name", "see database.max_tokens ", "per " + v, []string{v}},
		{"issue note: budget is no common word", noteHead, noteTail, []string{noteTail}},
		{"uncommon word in a long name", "see fit.ataebluz.max_tokens ", "now", []string{"ataebluz"}},
		{"token as a config name's word", "see " + word + ".max_tokens ", "now", []string{word}},
		{"config name with a digit", "see database.max_tokens2 ", "to set it", []string{"database.max_tokens2"}},
		{"short name of an uncommon word", "see budgt.max ", "to set it", []string{"budgt.max"}},
	}
	for _, f := range joinedForms {
		for _, tc := range tests {
			t.Run(f.name+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				text := strings.NewReplacer("{a}", tc.a, "{b}", tc.b).Replace(f.text)
				got, err := newRedactor(t).File([]byte(text))
				if err != nil {
					t.Fatal(err)
				}
				for _, s := range tc.masked {
					if strings.Contains(got, s) {
						t.Errorf("File(%q) = %q, want %q masked", text, got, s)
					}
				}
				switch {
				case tc.masked != nil:
				case f.credential && !markerRe.MatchString(got):
					t.Errorf("File(%q) = %q, want the note masked under a credential key", text, got)
				case f.credential:
				case f.lastJudged && (!strings.Contains(got, tc.a) || strings.Contains(got, tc.b)):
					t.Errorf("File(%q) = %q, want %q readable and %q masked", text, got, tc.a, tc.b)
				case !f.lastJudged && markerRe.MatchString(got):
					t.Errorf("File(%q) = %q, want it unchanged", text, got)
				}
			})
		}
	}
}

// The note's class is joined literals only: a literal nothing joins and
// a literal under a password word keep main's verdict (#608).
func TestRedactNoteOutsideItsClass(t *testing.T) {
	t.Parallel()
	tests := []struct{ name, text string }{
		{"lone conversion call", `token = str("Set database.max_tokens to raise the cap")`},
		{"lone heredoc line", "$token = <<<EOT\nSet database.max_tokens to raise it except here\nEOT;"},
		{"password word", "password = \"" + noteHead + "\" +\n\t\"" + noteTail + "\""},
		{"blank joins nothing", "token = \"\" +\n\t\"Set database.max_tokens to raise it\""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := newRedactor(t).File([]byte(tc.text))
			if err != nil {
				t.Fatal(err)
			}
			if !markerRe.MatchString(got) {
				t.Errorf("File(%q) = %q, want it masked as on main", tc.text, got)
			}
		})
	}
}

// joinedProse edge cases: what the note words add and what they must not.
func TestJoinedProse(t *testing.T) {
	t.Parallel()
	tests := []struct {
		literal string
		want    bool
	}{
		{noteHead, true},
		{noteTail, false},           // budget is no common word (#738)
		{"Enter to continue", true}, // proseOrURL's
		{"api.example.com/v1", true},
		{"EXCEPT where noted", true},
		{"Except where noted", true},
		{"ExCept where noted", false}, // no case prose writes
		{"see database.max_tokens", true},
		{"see budget.max_tokens", false},       // budget is no common word (#738)
		{"see fit.ataebluz.max_tokens", false}, // the issue's random word (#738)
		{"see cli.bafxje.max_tokens", false},   // one word-like uncommon word under 10 letters (#738)
		{"see `budget.max_tokens`", false},     // backticks are no prose punctuation
		{"see database.host", true},
		{"see model.api_key", false}, // "key" is no common word: an uncommon one under 16 bytes
		{"see server.api_token", true},
		{"see server.auth_token", false},      // auth is a secret word, not a common one (#738)
		{"budget.max_tokens", false},          // one field: no prose
		{"except", false},                     // one word
		{"see Database.max_tokens", false},    // a capital in a name
		{"see database.max_tokens2", false},   // a digit
		{"see database_max_tokens", false},    // no dot
		{"see dead.beef", false},              // hex letters only
		{"see budgt.max", false},              // uncommon under 16 bytes
		{"see budgt.qwrtx_tokens", false},     // two uncommon
		{"see zzkq.max_tokens_value", false},  // uncommon and not a word
		{"see bodegamento.max_tokens", false}, // uncommon of 10 bytes or more
		{"except kQxZpLmWbTrQ", false},        // a token after a function word
		{"see database.max_tokens kQxZpLmWbTrQ", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := joinedProse(tc.literal); got != tc.want {
			t.Errorf("joinedProse(%q) = %v, want %v", tc.literal, got, tc.want)
		}
	}
}

// noteWraps put a random token {v} beside a function word or a config
// name, or in a config name, and main's twin of each: the same sentence
// with a common word in place of the note word, or with the token as a
// word of prose, which proseOrURL judges.
var noteWraps = []struct{ note, twin string }{
	{"except {v}", "value {v}"},
	{"Token {v} though", "Token {v} value"},
	{"see database.max_tokens {v}", "see value {v}"},
	{"see {v}", "see {v}"},
	{"see database.{v}", "see {v}"},
	{"see {v}.max_tokens", "see {v}"},
}

// A function word or a config name beside a random token spares it no
// more than a common word does on main (proseOrURL), and a random token
// of 10 bytes or more is never taken for a config name or one of its
// words (#608): of every alphabet of TestProseOrURLSparesNoRandomToken,
// lowercase letters and lowercase letters with "." and "_", and each
// length from 10 to 40 bytes. It draws noteDraws() tokens of each shape.
func TestJoinedProseSparesNoRandomToken(t *testing.T) {
	t.Parallel()
	alphabets := append(slices.Clone(tokenAlphabets),
		struct{ name, alphabet string }{"base64", alnum + "+/"},
		struct{ name, alphabet string }{"lowercase", "abcdefghijklmnopqrstuvwxyz"},
		struct{ name, alphabet string }{"dotted", "abcdefghijklmnopqrstuvwxyz._"})
	seed := uint64(0)
	for _, a := range alphabets {
		for n := 10; n <= 40; n++ {
			seed++
			rng := rand.New(rand.NewPCG(608, seed))
			t.Run(a.name+"/"+strconv.Itoa(n), func(t *testing.T) {
				t.Parallel()
				for range noteDraws() {
					v := fakeToken(rng, a.alphabet, n)
					for _, w := range noteWraps {
						s, twin := strings.ReplaceAll(w.note, "{v}", v), strings.ReplaceAll(w.twin, "{v}", v)
						if joinedProse(s) && !proseOrURL(twin) {
							t.Fatalf("joinedProse(%q) = true, want false: proseOrURL(%q) = false", s, twin)
						}
					}
				}
			})
		}
	}
}

// noteDraws is how many tokens of each shape
// TestJoinedProseSparesNoRandomToken draws: 5,000, and 100 under -race,
// which runs the regexp engine about 20 times slower, so the package
// stays within its 10-minute timeout (#607). At 20,000 the test took 200
// seconds over 7 alphabets and found nothing more (#608).
func noteDraws() int {
	if raceEnabled {
		return raceTokenDraws / 100
	}
	return tokenDraws() / 40
}

// dottedTokens are the random token shapes a config name can take a piece
// of: lowercase letters with "." and "_", with "." only, and with one ".".
var dottedTokens = []struct {
	name  string
	token func(rng *rand.Rand, n int) string
}{
	{"dots and underscores", func(rng *rand.Rand, n int) string {
		return fakeToken(rng, "abcdefghijklmnopqrstuvwxyz._", n)
	}},
	{"dots", func(rng *rand.Rand, n int) string { return fakeToken(rng, "abcdefghijklmnopqrstuvwxyz.", n) }},
	{"one dot", func(rng *rand.Rand, n int) string {
		v := []byte(fakeToken(rng, "abcdefghijklmnopqrstuvwxyz", n))
		v[1+rng.IntN(n-2)] = '.'
		return string(v)
	}},
}

// No random dotted token is spared as a config name (#738): at the start
// of a config name in a note joined to another literal under a key that
// names text (tokenNote = "see fit.ataebluz.max_tokens" + "now", textKey:
// a credential key such as token masks the note anyway, #683), no token of
// each shape, over each length from 10 to 40 bytes, is sent through File,
// each with a fresh Redactor so no earlier value is swept. Before #738 one
// uncommon word-like word was allowed and 6 of 465,000 were sent (1, 5
// and 0 per shape). It draws noteDraws() tokens of each length, 155,000
// per shape, and skips under -race (skipUnderRace, #76): the job without
// -race runs it in full.
func TestConfigNameSparesNoDottedToken(t *testing.T) {
	t.Parallel()
	skipUnderRace(t)
	for i, s := range dottedTokens {
		rng := rand.New(rand.NewPCG(608, uint64(1_000+i)))
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			draws, judged := 0, 0
			for n := 10; n <= 40; n++ {
				for range noteDraws() {
					v := s.token(rng, n)
					draws++
					if !joinedProse("see " + v + ".max_tokens") {
						continue
					}
					judged++
					text := `tokenNote = "see ` + v + `.max_tokens" + "now"`
					got, err := newRedactor(t).File([]byte(text))
					if err != nil {
						t.Fatalf("File(%q): %v", text, err)
					}
					if strings.Contains(got, v) {
						t.Errorf("File(%q) = %q, want %q masked", text, got, v)
					}
				}
			}
			t.Logf("%s: %d of %d taken for a note", s.name, judged, draws)
		})
	}
}
