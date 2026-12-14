package redact

import (
	"regexp"
	"strings"
	"unicode"
)

// codeWord is one lowercase word of a code name, ending in digits at most:
// sha2, profile, settings2. A random token has digits inside its runs of
// letters (k9x2m4, a1b2c3), which no word does.
const codeWord = `[a-z]+[0-9]*`

// codeNameRe matches a value that names code, not a credential, in the
// places #565 newly reads (list items, a value under its own name): a
// dotted path of words (user.profile.settings2), a host and port
// (api.example.com:8080), an algorithm or option name of words and
// numbers (aes128-ctr, hmac-sha2-256, chacha20-poly1305); an import path
// or URL is codeHostPath's. Where main already judged a value, it is not
// applied, so no value masked before is kept now (A1 on #569).
var codeNameRe = regexp.MustCompile(`^(?:` +
	codeWord + `(?:\.` + codeWord + `){2,}` +
	`|` + codeWord + `(?:[.-]` + codeWord + `)+:[0-9]{1,5}` +
	`|` + codeWord + `(?:[-@.](?:` + codeWord + `|[0-9]+))+` +
	`)$`)

// codeHostPathRe is the import path or URL a code name may be: a
// lowercase domain whose path segments are words too (github.com/foo/bar).
var codeHostPathRe = regexp.MustCompile(`^[a-z0-9-]+(?:\.[a-z0-9-]+)*\.[a-z]{2,}(?:/` +
	codeWord + `(?:[-_]` + codeWord + `)*)+/?$`)

// codeHostPath reports an import path or URL that names code: the
// codeHostPathRe form of a host and path (hostPathWords) whose words are
// code (codeWords).
func codeHostPath(v string) bool {
	return codeHostPathRe.MatchString(v) && hostPathWords(v, codeWords)
}

// codeLike reports a value that names code: codeNameRe whose words read as
// words (codeNameWords), an import path or URL of such words
// (codeHostPath), or an identifier of words (identifierLike). A
// value of hex digits and separators only is a token (a UUID, ace032-afe,
// deadbeef-1234), whatever words its letters spell. Not one of 200,000
// random tokens of each length from 10 to 40 bytes, alphanumeric, letters,
// base64url or lowercase hex with dashes, nor of random UUIDs, reads as a
// code name (TestCodeLikeSparesRandomTokens, #578). A passphrase of
// common words does (NewServerConfig42): it is spelled as a code name is.
func codeLike(v string) bool {
	v = strings.TrimSpace(v)
	if hexOnly(v) {
		return false
	}
	return codeNameRe.MatchString(v) && codeNameWords(v) || codeHostPath(v) || identifierLike(v)
}

// hexOnly reports a value of hex digits and the separators a code name
// or a URL takes (codeNameRe, hostPathWords), with no other letter.
func hexOnly(v string) bool {
	return strings.Trim(v, "0123456789abcdefABCDEF-.@:/_") == ""
}

// maxNumberDigits bounds a number in a code name: a port or a key size
// (8080, 25519) has at most five digits, a year or a random number used as
// a password more (pass-8273645192, md5-8273645192).
const maxNumberDigits = 5

// codeNameWords reports a code name whose every part is code
// (codeNamePart) and whose words are common, all but one in a long value
// (uncommonAllowed): prod-db-pass-8812 and pass2024 are not code, while
// hmac-sha2-256, aes-128-gcm and api.example.com:8080 are.
func codeNameWords(v string) bool {
	return codeWords(v, strings.FieldsFunc(v, isCodeNameSeparator))
}

// codeWords is codeNameWords on v already split into its parts, which is
// also codeLike's word policy for a host and path (hostPathWords).
func codeWords(v string, parts []string) bool {
	uncommon := uncommonAllowed(v)
	for _, part := range parts {
		ok, common := codeNamePart(part)
		if !ok {
			return false
		}
		if !common {
			if uncommon == 0 {
				return false
			}
			uncommon--
		}
	}
	return true
}

// codeNamePart reports whether one part of a code name is code, and
// whether it is common. A number of at most maxNumberDigits digits is; a
// cipher, hash or protocol name (algorithmWords) is, ending in a number
// of that size (sha256, poly1305, curve25519); any other word must read as
// one (wordLike), end in at most two digits and name no credential
// (credentialWord), and is common when commonWord says so.
func codeNamePart(part string) (ok, common bool) {
	letters := strings.TrimRight(part, "0123456789")
	digits := len(part) - len(letters)
	if letters == "" || algorithmWords[letters] {
		return digits <= maxNumberDigits, true
	}
	if digits > 2 || !wordLike(letters) || credentialWord(letters) {
		return false, false
	}
	return true, commonWord(letters)
}

// isCodeNameSeparator reports the characters codeNameRe puts between words.
func isCodeNameSeparator(r rune) bool {
	return strings.ContainsRune(".-@:", r)
}

// identifierLike reports a camel or snake case identifier of two words or
// more, with at most two digits at its end: MyConfigKeyName1,
// SomeSetting_Name2. Each word must read as one (identifierWord), name no
// credential (SuperSecretPassword1, credentialWord) and be common, all but
// one in a long value (uncommonAllowed), and the letters
// hold vowels as words do (a third or more). A random token of letters has
// its capitals and vowels where no word puts them.
func identifierLike(v string) bool {
	body := strings.TrimRight(v, "0123456789")
	if len(v)-len(body) > 2 || body == "" {
		return false
	}
	words := identifierWords(body)
	if len(words) < 2 {
		return false
	}
	uncommon := uncommonAllowed(v)
	for i, w := range words {
		if !identifierWord(i, w) || credentialWord(w) {
			return false
		}
		if len(w) > 2 && !commonWord(w) {
			if uncommon == 0 {
				return false
			}
			uncommon--
		}
	}
	return vowelShare(body) >= 0.3 && rareLetters(body) <= 1
}

// identifierWord reports the word at index i of an identifier that reads
// as one: a vowel, no run of four consonants or three vowels, a "q" only
// before a "u" (wordLike). A word of one or two letters counts only first
// and only when it is a word (shortWords: myConfig, isEnabled), since
// random letters split into short words at their capitals (UsUfyemGes)
// far more often than names do.
func identifierWord(i int, w string) bool {
	if len(w) < 3 {
		return i == 0 && shortWords[strings.ToLower(w)]
	}
	return wordLike(w)
}

// rareLetters counts the letters words seldom hold: j, q, x and z.
func rareLetters(s string) int {
	n := 0
	for _, r := range strings.ToLower(s) {
		if strings.ContainsRune("jqxz", r) {
			n++
		}
	}
	return n
}

// identifierWords splits a camel or snake case name into its words, or
// returns nil when it holds a character other than a letter, "_" or "-",
// or two capitals in a row.
func identifierWords(s string) []string {
	var words []string
	start := 0
	for i, r := range s {
		switch {
		case r == '_' || r == '-':
			words = append(words, s[start:i])
			start = i + 1
		case unicode.IsUpper(r) && r < unicode.MaxASCII:
			if i > 0 && unicode.IsUpper(rune(s[i-1])) {
				return nil
			}
			if i > start {
				words = append(words, s[start:i])
			}
			start = i
		case r < 'a' || r > 'z':
			return nil
		}
	}
	return append(words, s[start:])
}

// wordRe rejects what a word does not hold: four consonants or three
// vowels in a row, or a "q" not before a "u".
var wordRe = regexp.MustCompile(`[bcdfghjklmnpqrstvwxyz]{4}|[aeiou]{3}|q(?:[^u]|$)|aa|ii|uu|yy|ww|hh|jj|kk|vv|yh|wh$`)

// wordLike reports a word with a vowel whose letters wordRe accepts and
// that starts and ends as English words do (wordOnset, wordCoda).
func wordLike(w string) bool {
	w = strings.ToLower(w)
	return strings.ContainsAny(w, "aeiouy") && !wordRe.MatchString(w) && wordOnset(w) && wordCoda(w)
}

// codas are the runs of two consonants or more a word may end with.
var codas = map[string]bool{
	"ng": true, "nt": true, "nd": true, "st": true, "rt": true, "rd": true, "rk": true, "rm": true,
	"rn": true, "rs": true, "ts": true, "ns": true, "ss": true, "ll": true, "ck": true, "ct": true,
	"ft": true, "lt": true, "ld": true, "lk": true, "mp": true, "sk": true, "sh": true, "ch": true,
	"th": true, "gs": true, "ks": true, "ps": true, "ds": true, "ms": true, "ls": true, "nk": true,
	"ngs": true, "nts": true, "rts": true, "rds": true, "ght": true, "sts": true, "cts": true,
	"rst": true, "tch": true, "nch": true, "rch": true, "ngth": true, "rms": true, "rks": true,
}

// wordCoda reports a word that ends in a vowel, one consonant or one of
// codas; a "y" at the end counts as a vowel (retry, key).
func wordCoda(w string) bool {
	n := strings.LastIndexAny(w, "aeiouy") + 1
	return len(w)-n <= 1 || codas[w[n:]]
}

// onsets are the runs of two consonants or more a word may start with.
var onsets = map[string]bool{
	"bl": true, "br": true, "ch": true, "cl": true, "cr": true, "dr": true, "fl": true, "fr": true,
	"gl": true, "gr": true, "kn": true, "ph": true, "pl": true, "pr": true, "sc": true, "sh": true,
	"sk": true, "sl": true, "sm": true, "sn": true, "sp": true, "st": true, "sw": true, "th": true,
	"tr": true, "tw": true, "wh": true, "wr": true, "str": true, "sch": true, "spr": true, "thr": true,
	"scr": true, "spl": true, "shr": true, "chr": true,
}

// wordOnset reports a word that starts with a vowel, one consonant or
// one of onsets.
func wordOnset(w string) bool {
	if len(w) > 1 && w[0] == 'y' && !strings.ContainsRune("aeiou", rune(w[1])) {
		return false // a "y" before a consonant starts no word (ykfu, yttrium aside)
	}
	n := strings.IndexAny(w, "aeiouy")
	return n <= 1 || onsets[w[:n]]
}

// vowelShare is the share of vowels among the letters of s.
func vowelShare(s string) float64 {
	letters, vowels := 0, 0
	for _, r := range strings.ToLower(s) {
		if r < 'a' || r > 'z' {
			continue
		}
		letters++
		if strings.ContainsRune("aeiou", r) {
			vowels++
		}
	}
	if letters == 0 {
		return 0
	}
	return float64(vowels) / float64(letters)
}
