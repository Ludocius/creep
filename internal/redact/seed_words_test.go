package redact

import (
	"crypto/sha256"
	"encoding/hex"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

// bip39Path is the BIP 39 English word list, unchanged from upstream
// (testdata/bip39/NOTICE: source, license and this hash).
const (
	bip39Path   = "testdata/bip39/english.txt"
	bip39SHA256 = "2f5eed53a4727b4bf8880d8f3f199efc90e58503646d9ff8eff3a2ed3b24dbda"
)

// Guard (auditor A1 on #633): seedPhraseShape is only as good as its two
// lists. A notSeedWords entry that is a BIP39 word would send every seed
// holding it, and a BIP39 word that seedWordRe refuses would send every
// seed holding that one; the test fails on either, and on a seed of words
// drawn from the whole list that seedPhraseShape refuses.
func TestSeedWordsMatchBIP39(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(bip39Path)
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != bip39SHA256 {
		t.Fatalf("%s: sha256 %x, want %s: the list is not the upstream one", bip39Path, sum, bip39SHA256)
	}
	list := strings.Fields(string(data))
	if len(list) != 2048 {
		t.Fatalf("%s: %d words, want 2048", bip39Path, len(list))
	}
	inList := make(map[string]bool, len(list))
	for _, w := range list {
		inList[w] = true
	}
	draws := 500
	if raceEnabled {
		draws = 20
	}
	rng := rand.New(rand.NewPCG(627, 4))
	tests := []struct {
		name  string
		check func() []string
	}{
		{"no function word is a BIP39 word", func() []string {
			var bad []string
			for w := range notSeedWords {
				if inList[w] {
					bad = append(bad, w)
				}
			}
			return bad
		}},
		{"every BIP39 word fits seedWordRe", func() []string {
			var bad []string
			for _, w := range list {
				if !seedWordRe.MatchString(w) {
					bad = append(bad, w)
				}
			}
			return bad
		}},
		{"every drawn seed of 12 to 24 words is a seed phrase", func() []string {
			var bad []string
			for range draws {
				words := make([]string, minSeedWords+rng.IntN(13))
				for i := range words {
					words[i] = list[rng.IntN(len(list))]
				}
				if seed := strings.Join(words, " "); !seedPhraseShape(seed) {
					bad = append(bad, seed)
				}
			}
			return bad
		}},
	}
	for _, tc := range tests {
		if bad := tc.check(); len(bad) > 0 {
			t.Errorf("%s: fails for %q", tc.name, bad)
		}
	}
}
