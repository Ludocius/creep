package redact

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
)

// Values with digits inside their runs of letters, a random path after a
// domain, hex digits and dashes (a UUID, ace032-afe), a word that reads as
// no word (db) or a word ending in a long number are tokens, not code
// names: codeLike does not spare them as list items or under their own
// name (A3 and T4 on #569, #578).
func TestRedactCodeLikeTokensMasked(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(569, 1))
	random := fakeToken(rng, alnum, 24) + "7"
	values := []string{
		"a1b2c3d4e5-f6a7b8c9d0-e1f2a3b4c5", "k9x2m4q7z1.p3w8r6t5y2.h4j7", "a3f9-b2c8-d1e7-f6a5",
		"tr0ub4dor-3x-9kq", "deploy@k8s-prod.x9q2z", "aws4.hmac.sha256x9", "example.com/" + random,
		"ace032-afe", "deadbeef-1234-5678-abcd-ef0123456789", fakeUUIDv4(rng), "ace0-fade-0bad-cafe",
		"prod-db-pass-8812", "winter-garden-pass2024", "necic-imky1", "FilVocbsi1",
		"CorrectHorseBattery42", "correct-horse-battery-staple9", "ulodoSiritaecu77",
		// Credential words (#587) and long numbers (T2 on #586), split so
		// the repository's own secrets scan does not read them as keys.
		"Super" + "Secret" + "Password1", "secret-" + "password-key1", "admin-" + "password-12",
		"ProductionDatabase" + "Password9", "secret-" + "pass-2024", "pass-" + "8273645192",
		"md5-" + "8273645192", "ServiceApi" + "Token7",
	}
	forms := []string{`auth = "token=\"{v}\""`, `token = "\"a\" \"{v}\" \"b\""`}
	for _, form := range forms {
		for _, v := range values {
			text := strings.ReplaceAll(form, "{v}", v) + "\n"
			assertMasked(t, form+" "+v, text, v, nil)
		}
	}
}

// Code names on the paths #565 newly reads stay readable: an algorithm, an
// identifier of words, an import path and a dotted path (T3 on #569).
func TestCodeLikeNames(t *testing.T) {
	t.Parallel()
	for _, v := range []string{
		"aes128-ctr", "hmac-sha2-256", "chacha20-poly1305", "MyConfigKeyName1", "SomeSetting_Name2",
		"maxRetryCount", "github.com/foo/bar", "user.profile.settings2", "api.example.com:8080",
		"aes-128-gcm", "ssh-ed25519", "curve25519-sha256", "hmac-sha2-256-etm@openssh.com",
		"ecdsa-sha2-nistp256", "isEnabledFlag", "myConfigName", "aes256-gcm", "x25519-kyber768",
		"rsa-sha2-512", "ProductionDatabaseKeyName1",
	} {
		if !codeLike(v) {
			t.Errorf("codeLike(%q) = false, want true", v)
		}
	}
}

// fakeUUIDv4 returns a random version 4 UUID.
func fakeUUIDv4(rng *rand.Rand) string {
	const hex = "0123456789abcdef"
	return fakeToken(rng, hex, 8) + "-" + fakeToken(rng, hex, 4) + "-4" + fakeToken(rng, hex, 3) + "-" +
		fakeToken(rng, "89ab", 1) + fakeToken(rng, hex, 3) + "-" + fakeToken(rng, hex, 12)
}

// tokenAlphabets are the random token shapes #578 measured codeLike on.
var tokenAlphabets = []struct{ name, alphabet string }{
	{"alnum", alnum},
	{"letters", "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"},
	{"base64url", alnum + "-_"},
	{"lowercase hex with dashes", "0123456789abcdef-"},
}

// codeLikeToken returns a random token for the fuzzers: a UUID, or one of
// tokenAlphabets from 10 to 40 bytes that starts with a letter or digit
// and ends in a digit, so neither the generic rule's word exemption (#167)
// nor a "-" at its edge decides whether it is masked; codeLike must.
func codeLikeToken(rng *rand.Rand) string {
	k := rng.IntN(len(tokenAlphabets) + 1)
	if k == len(tokenAlphabets) {
		return fakeUUIDv4(rng)
	}
	n := 10 + rng.IntN(31)
	return fakeToken(rng, alnum, 1) + fakeToken(rng, tokenAlphabets[k].alphabet, n-2) + fakeToken(rng, digits, 1)
}

// Not one of 200,000 random tokens of each alphabet and each length from
// 10 to 40 bytes (the generic rule's shape starts at 10), nor of random
// UUIDs or groups of hex, reads as a code name, so codeLike spares no
// random token of these shapes (#578; main spared up to 2,962 of 200,000).
// Under -race, which runs it about 20 times slower, each shape draws
// raceTokenDraws tokens, so the package stays within its CI timeout
// (#607); the test job without -race draws all 200,000.
func TestCodeLikeSparesRandomTokens(t *testing.T) {
	t.Parallel()
	type shape struct {
		name  string
		token func(*rand.Rand) string
	}
	shapes := []shape{
		{"uuid4", fakeUUIDv4},
		{"hex groups", func(rng *rand.Rand) string {
			const hex = "0123456789abcdef"
			return fakeToken(rng, hex, 4) + "-" + fakeToken(rng, hex, 4) + "-" + fakeToken(rng, hex, 4) + "-" + fakeToken(rng, hex, 4)
		}},
	}
	for _, a := range tokenAlphabets {
		for n := 10; n <= 40; n++ {
			shapes = append(shapes, shape{a.name + "/" + strconv.Itoa(n), func(rng *rand.Rand) string {
				return fakeToken(rng, a.alphabet, n)
			}})
		}
	}
	seed := uint64(578)
	for _, s := range shapes {
		seed++
		rng := rand.New(rand.NewPCG(578, seed))
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			for range tokenDraws() {
				if v := s.token(rng); codeLike(v) {
					t.Fatalf("codeLike(%q) = true, want false for a random token", v)
				}
			}
		})
	}
}

// raceTokenDraws is how many tokens of each shape
// TestCodeLikeSparesRandomTokens draws under -race.
const raceTokenDraws = 10_000

// tokenDraws is how many tokens of each shape it draws.
func tokenDraws() int {
	if raceEnabled {
		return raceTokenDraws
	}
	return 200_000
}
