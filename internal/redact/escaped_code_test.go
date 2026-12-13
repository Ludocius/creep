package redact

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// Values with digits inside their runs of letters, or a random path after
// a domain, are tokens, not code names: codeLike does not spare them as
// list items or under their own name (A3 and T4 on #569).
func TestRedactCodeLikeTokensMasked(t *testing.T) {
	t.Parallel()
	random := fakeToken(rand.New(rand.NewPCG(569, 1)), alnum, 24) + "7"
	values := []string{
		"a1b2c3d4e5-f6a7b8c9d0-e1f2a3b4c5", "k9x2m4q7z1.p3w8r6t5y2.h4j7", "a3f9-b2c8-d1e7-f6a5",
		"tr0ub4dor-3x-9kq", "deploy@k8s-prod.x9q2z", "aws4.hmac.sha256x9", "example.com/" + random,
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
	} {
		if !codeLike(v) {
			t.Errorf("codeLike(%q) = false, want true", v)
		}
	}
}

// Not one of 200,000 random 16-character tokens reads as a code name, so
// codeLike never spares a random token (tester T4 on #569 found 69).
func TestCodeLikeSparesRandomTokens(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewPCG(569, 2))
	for i := 0; i < 200_000; i++ {
		if v := fakeToken(rng, alnum, 16); codeLike(v) {
			t.Fatalf("codeLike(%q) = true, want false for a random token", v)
		}
	}
}
