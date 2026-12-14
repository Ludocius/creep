package redact

import (
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// hostPathWords decides once what a URL is and where its words end for
// both word policies (#592): a value with no "/", or a character no URL
// holds, never reaches a policy, and the scheme is not a word.
func TestHostPathWords(t *testing.T) {
	t.Parallel()
	tests := []struct {
		value string
		rest  string
		words []string // nil: the policy is not asked
	}{
		{"github.com/foo/bar", "github.com/foo/bar", []string{"github", "com", "foo", "bar"}},
		{"https://api.example.com:8443/v2/users", "api.example.com:8443/v2/users",
			[]string{"api", "example", "com", "8443", "v2", "users"}},
		{"/v2/users?sort=name&page=2", "/v2/users?sort=name&page=2",
			[]string{"v2", "users", "sort", "name", "page", "2"}},
		{"a_b-c~d/e/", "a_b-c~d/e/", []string{"a", "b", "c", "d", "e"}},
		{"api.example.com", "", nil},           // no "/": a dotted value
		{"api.example.com:8080", "", nil},      // a host and port, no path
		{"/Ab+cd/ef", "", nil},                 // "+" is no URL path
		{"a b/c", "", nil},                     // a blank
		{"x/y#frag", "", nil},                  // "#" is not read
		{"user@example.com/p", "", nil},        // "@" (a password before it)
		{"api.example.com:123456/v1", "", nil}, // a port of six digits
		{"Bearer\\\"/x", "", nil},              // an escaped quote
		{"x.io/v1/deadbeef-cafe1", "", nil},    // a hex segment of 10 bytes or more
		{"https://abcdef0123.de/x", "", nil},   // a hex host segment, after the scheme
		{"x.io/v1/deadbeef1", "x.io/v1/deadbeef1", []string{"x", "io", "v1", "deadbeef1"}}, // 9 bytes
		{"", "", nil},
	}
	for _, tc := range tests {
		var rest string
		var words []string
		got := hostPathWords(tc.value, func(r string, w []string) bool {
			rest, words = r, w
			return true
		})
		if got != (tc.words != nil) || rest != tc.rest || !slices.Equal(words, tc.words) {
			t.Errorf("hostPathWords(%q) = %v, %q, %q; want %v, %q, %q",
				tc.value, got, rest, words, tc.words != nil, tc.rest, tc.words)
		}
	}
}

// Both word policies read a URL through hostPathWords, and each keeps its
// own rules (#592): a name one spares, the other may mask.
func TestHostPathPolicies(t *testing.T) {
	t.Parallel()
	tests := []struct {
		value       string
		code, prose bool
	}{
		{"github.com/foo/bar", true, true},
		{"api.example.com/v1", false, true},        // "v" reads as no code word
		{"https://example.com/docs", false, true},  // a scheme: no code name
		{"Example.com/Docs/Index", false, true},    // capitals: no code name
		{"example.com/deadbeefcafe", false, false}, // a hex segment (codeLike spared it before #592)
		{"github.com/cfb00462-e7", false, false},   // a hex segment (codeLike spared it before #592)
		{"example.com/pass-8273645192", false, false},
		{"example.com/a1b2c3d4e5", false, false},
	}
	for _, tc := range tests {
		if got := codeLike(tc.value); got != tc.code {
			t.Errorf("codeLike(%q) = %v, want %v", tc.value, got, tc.code)
		}
		if got := urlLike(tc.value); got != tc.prose {
			t.Errorf("urlLike(%q) = %v, want %v", tc.value, got, tc.prose)
		}
	}
}

// Not one random token of the shapes #578 measured, after a host or in a
// URL's path, is spared by either word policy (hostPathWords): codeLike's
// sweep draws no "/", so this is the one that reaches its host and path
// form with random tokens. Under -race it draws a tenth of tokenDraws.
func TestHostPathSparesNoRandomToken(t *testing.T) {
	t.Parallel()
	wraps := []string{"github.com/{v}", "example.com/docs/{v}", "https://api.example.com/v1/{v}"}
	seed := uint64(0)
	for _, a := range tokenAlphabets {
		for n := 10; n <= 40; n++ {
			seed++
			rng := rand.New(rand.NewPCG(592, seed))
			t.Run(a.name+"/"+strconv.Itoa(n), func(t *testing.T) {
				t.Parallel()
				for range tokenDraws() / 10 {
					v := fakeToken(rng, a.alphabet, n)
					for _, w := range wraps {
						s := strings.ReplaceAll(w, "{v}", v)
						if codeLike(s) || urlLike(s) {
							t.Fatalf("codeLike or urlLike(%q) = true, want false for a random token", s)
						}
					}
				}
			})
		}
	}
}
