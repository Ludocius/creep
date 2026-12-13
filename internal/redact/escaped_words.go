package redact

import (
	_ "embed"
	"strings"
)

// shortCodeName is the length under which every word of a code name must
// be common (commonWords); from it on, one word may be any word that
// wordLike accepts (a product name: AirtableApiKey). Random letters read
// as pronounceable words often enough that, with any word allowed, 1 of
// 200,000 random 16-character alphanumeric tokens was spared, and up to
// 52 of 200,000 at 10 letters on main (#578).
const shortCodeName = 16

// commonWordsFile lists the lowercase words of three letters or more,
// split at capitals, that at least 20 files of the Go 1.27.5 standard
// library hold in identifiers or comments, kept only when wordLike accepts
// them: data, one word per line, sorted (TestCommonWordsFile).
//
//go:embed codewords.txt
var commonWordsFile string

// commonWords are the words of commonWordsFile.
var commonWords = wordSet(commonWordsFile)

// wordSet returns the words of s as a set.
func wordSet(s string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(s) {
		set[w] = true
	}
	return set
}

// uncommonAllowed is how many words of the code name v may be missing
// from commonWords (shortCodeName).
func uncommonAllowed(v string) int {
	if len(v) < shortCodeName {
		return 0
	}
	return 1
}

// commonWord reports a word of commonWords, alone or with a plural "s" or
// "es".
func commonWord(w string) bool {
	w = strings.ToLower(w)
	return commonWords[w] || commonWords[strings.TrimSuffix(w, "s")] || commonWords[strings.TrimSuffix(w, "es")]
}

// algorithmWords are the letters of cipher, hash, mode and protocol names
// that do not read as words (ctr, gcm, ssh) or end in more than two digits
// (sha256, poly1305, curve25519), so codeNameWords keeps aes128-ctr,
// hmac-sha2-256, chacha20-poly1305, ssh-ed25519 and
// hmac-sha2-256-etm@openssh.com readable.
var algorithmWords = map[string]bool{
	"aes": true, "des": true, "rsa": true, "dsa": true, "ecdsa": true, "ecdh": true, "ecdhe": true,
	"dh": true, "dhe": true, "sha": true, "md": true, "hmac": true, "ctr": true, "cbc": true,
	"gcm": true, "ecb": true, "cfb": true, "ofb": true, "ccm": true, "ocb": true, "xts": true,
	"siv": true, "pss": true, "oaep": true, "pkcs": true, "poly": true, "chacha": true,
	"xchacha": true, "curve": true, "ed": true, "x": true, "nistp": true, "secp": true, "kdf": true,
	"hkdf": true, "pbkdf": true, "cmac": true, "gmac": true, "umac": true, "etm": true, "tls": true,
	"ssl": true, "ssh": true, "openssh": true, "libssh": true, "rc": true, "blake": true,
	"ripemd": true, "mlkem": true, "mldsa": true, "sntrup": true, "crc": true, "fnv": true,
	"utf": true, "ucs": true, "iso": true, "rfc": true, "pem": true, "der": true, "jwk": true,
	"jws": true, "jwe": true, "hs": true, "rs": true, "es": true, "ps": true, "argon": true,
	"scrypt": true, "bcrypt": true, "http": true, "https": true, "ipv": true, "int": true,
	"uint": true, "float": true,
}

// shortWords are the words of one or two letters an identifier may start
// with (myConfig, isEnabled, onClose, toString).
var shortWords = map[string]bool{
	"my": true, "is": true, "on": true, "to": true, "in": true, "at": true, "by": true,
	"of": true, "as": true, "no": true, "do": true, "go": true, "up": true, "an": true, "or": true,
	"if": true, "be": true, "we": true, "so": true,
}
