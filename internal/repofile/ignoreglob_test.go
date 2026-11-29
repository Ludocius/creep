package repofile

import "testing"

// TestGitGlob (v0.6 tester review): a name path.Match reads as git does
// converts, "[!" only when the bracket opens a class; any other class
// git accepts but path.Match refuses or reads otherwise, and a trailing
// backslash, is unsupported, never matched as something else.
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
		{`x\[!`, `x\[!`, true}, // escaped: a literal "[!", not a class
		{`\*`, `\*`, true},
		{"a]b", "a]b", true},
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

// TestGitIgnoreParsesLikeGit holds the tester's three repros: a negation
// git honors is never lost (the pattern is unsupported, so the caller
// proves nothing), an escaped "[!" stays literal, and `\\ ` is a quoted
// backslash followed by a trailing space git drops.
func TestGitIgnoreParsesLikeGit(t *testing.T) {
	g := ParseGitIgnore(".", []byte("gen/*\n!gen/[[:lower:]]*.c\n"))
	if g.Size().Unsupported != 1 {
		t.Errorf("POSIX class: Unsupported = %d, want 1", g.Size().Unsupported)
	}
	tests := []struct {
		data, rel string
		dir, want bool
	}{
		{`x\[!` + "\n", "x[!", true, true},
		{`x\[!` + "\n", "x[^", true, false},
		{`a\\ ` + "\n", `a\`, false, true},
		{`a\\ ` + "\n", `a\ `, false, false},
		{`a\ ` + "\n", "a ", false, true},
	}
	for _, tt := range tests {
		if _, got := ParseGitIgnore(".", []byte(tt.data)).Match(tt.rel, tt.dir); got != tt.want {
			t.Errorf("%q against %q: ignored = %v, want %v", tt.data, tt.rel, got, tt.want)
		}
	}
}
