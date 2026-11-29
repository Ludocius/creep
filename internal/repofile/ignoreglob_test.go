package repofile

import "testing"

// TestGitGlob (v0.6 tester reviews): only the allowlisted grammar
// converts; every form git and path.Match may read apart (escapes,
// "]" outside or first in a class, "-" at a class edge, reversed or
// mixed ranges, POSIX classes, "**" beside other characters, non-ASCII)
// is unsupported, never matched as something else.
func TestGitGlob(t *testing.T) {
	tests := []struct {
		name, want string
		ok         bool
	}{
		{"*.gen", "*.gen", true},
		{"[Bb]in", "[Bb]in", true},
		{"[!x]y", "[^x]y", true},
		{"[^x]y", "[^x]y", true},
		{"[a-c]", "[a-c]", true},
		{"**", "**", true},
		{"a?c", "a?c", true},
		{"[a-z0-9_.]x", "[a-z0-9_.]x", true},
		{`x\[!`, "", false},
		{`\*`, "", false},
		{"a]b", "", false},
		{"[g-a]en", "", false},
		{"[Z-a]", "", false},
		{"[a-c-e]", "", false},
		{"lib**", "", false},
		{"**lib", "", false},
		{"a**b", "", false},
		{"[*]", "", false},
		{"", "", false},
		{"é", "é", true},
		{"é*", "", false},
		{"[]a]", "", false},
		{"[!]a]", "", false},
		{"[a-]", "", false},
		{"[-a]", "", false},
		{"[[:lower:]]*.c", "", false},
		{`[\]]`, "", false},
		{"[é]", "", false},
		{"[bad", "", false},
		{`ok\`, "", false},
	}
	for _, tt := range tests {
		got, ok := gitGlob(tt.name)
		if got != tt.want || ok != tt.ok {
			t.Errorf("gitGlob(%q) = %q, %v; want %q, %v", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}

// TestGitIgnoreParsesLikeGit holds the testers' repros: each pattern git
// and path.Match read apart is unsupported, so the caller proves nothing
// and a git negation is never lost; trailing spaces trim as in git.
func TestGitIgnoreParsesLikeGit(t *testing.T) {
	for _, data := range []string{
		"gen/*\n!gen/[[:lower:]]*.c\n", `x\[!` + "\n", `a\\ ` + "\n",
		"gen/\n!/[g-a]en/\n", "vendor/\n!/lib**\n",
	} {
		if n := ParseGitIgnore(".", []byte(data)).Size().Unsupported; n != 1 {
			t.Errorf("%q: Unsupported = %d, want 1", data, n)
		}
	}
	for line, want := range map[string]string{"a  ": "a", `a\ `: `a\ `, `a\\ `: `a\\`, `a\`: `a\`} {
		if got := trimUnescapedSpaces(line); got != want {
			t.Errorf("trim %q = %q, want %q", line, got, want)
		}
	}
}
