package discover

import (
	"slices"
	"strings"
	"testing"
)

// TestJudgePerl: only perl's marker error means code, and only errors
// at the end of the input mean text; an error that may have stopped
// perl before the marker line is unclear, never text, so a stray
// syntax error cannot pass a scanner desync.
func TestJudgePerl(t *testing.T) {
	const marker = "Unrecognized character \\x01; marked by <-- HERE after <-- HERE near column 1 at - line 4.\n"
	tests := []struct {
		name, stderr string
		want         perlVerdict
	}{
		{"marker in code", marker, perlCode},
		{"marker after a syntax error", "syntax error at - line 1, near \"+;\"\n" + marker, perlCode},
		{"marker in an attribute list", "Invalid separator character '\x01' in attribute list at - line 3, near \"lvalue\n\"\n", perlCode},
		{"syntax OK", "- syntax OK\n", perlText},
		{"no output", "", perlText},
		{"string to EOF", "Can't find string terminator \"'\" anywhere before EOF at - line 1.\n", perlText},
		{"heredoc to EOF", "Can't find string terminator \"EOF\" anywhere before EOF at - line 2.\n", perlText},
		{"regex to EOF", "Search pattern not terminated at - line 1.\n", perlText},
		{"ternary to EOF", "Search pattern not terminated or ternary operator parsed as search pattern at - line 3.\n", perlText},
		{"substitution to EOF", "Substitution replacement not terminated at - line 1.\n", perlText},
		{"transliteration to EOF", "Transliteration pattern not terminated at - line 1.\n", perlText},
		{"glob to EOF", "Unterminated <> operator at - line 2.\n", perlText},
		{"syntax error at EOF", "syntax error at - line 3, at EOF\n- had compilation errors.\n", perlText},
		{"missing brace at EOF", "Missing right curly or square bracket at - line 1, at end of line\nsyntax error at - line 3, at EOF\nExecution of - aborted due to compilation errors.\n", perlText},
		{"syntax error before the marker", "syntax error at - line 1, near \"+;\"\n- had compilation errors.\n", perlUnclear},
		{"regex error", "Unmatched ( in regex; marked by <-- HERE in m/( <-- HERE / at - line 1.\n", perlUnclear},
		{"warning", "Useless use of a constant in void context at - line 1.\n- syntax OK\n", perlUnclear},
		{"other control byte", "Unrecognized character \\x02; marked by <-- HERE after <-- HERE near column 1 at - line 4.\n", perlUnclear},
		{"marker text inside another message", "syntax error at - line 2, near \"Unrecognized character \\x01\"\n", perlUnclear},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := judgePerl(tt.stderr); got != tt.want {
				t.Errorf("judgePerl = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestPerlCaseSafe: perl -c runs BEGIN, UNITCHECK and CHECK blocks, use,
// no and require, and *_ATTRIBUTES subs at compile time, so no case
// holding one of the refused words reaches perl; nor does one holding
// the marker byte.
func TestPerlCaseSafe(t *testing.T) {
	tests := []struct {
		name, snippet string
		ok            bool
	}{
		{"plain", "my $x = q{a};", true},
		{"word inside another", "my $user = 'nobody';", true},
		{"BEGIN", "BEGIN { system 'x' }", false},
		{"CHECK", "CHECK { 1 }", false},
		{"UNITCHECK", "UNITCHECK { 1 }", false},
		{"use", "use POSIX;", false},
		{"no", "no strict;", false},
		{"require", "require x;", false},
		{"do file", "do 'x.pl';", false},
		{"string eval", "eval 'x';", false},
		{"on a later line", "1;\nBEGIN { 1 }", false},
		{"marker byte", "1;\x01", false},
		{"attribute handler", "sub MODIFY_CODE_ATTRIBUTES { system 'x' } sub f :lvalue { 1 }", false},
		{"attribute handler in UNIVERSAL", "package UNIVERSAL; sub FETCH_SCALAR_ATTRIBUTES { 1 }", false},
		{"word ending in ATTRIBUTES", "my $x = 'MY_ATTRIBUTES';", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := perlCaseSafe(tt.snippet); (err == nil) != tt.ok {
				t.Errorf("perlCaseSafe(%q) = %v, want ok %v", tt.snippet, err, tt.ok)
			}
		})
	}
}

// TestPerlGen: the generator is deterministic for a seed, writes only
// cases perl -c may compile, and reaches every construct #614 names.
func TestPerlGen(t *testing.T) {
	a, b := generatedCases(7, 300), generatedCases(7, 300)
	if !slices.Equal(a, b) {
		t.Fatal("the same seed wrote different cases")
	}
	if c := generatedCases(8, 300); slices.Equal(a, c) {
		t.Fatal("another seed wrote the same cases")
	}
	all := strings.Join(generatedCases(614, perlDiffSnippets), "\n")
	for _, c := range generatedCases(614, perlDiffSnippets) {
		if err := perlCaseSafe(c); err != nil {
			t.Fatalf("%v: %q", err, c)
		}
	}
	constructs := []string{
		"'", `"`, "`", "q", "qq", "qw", "qx", "qr", "m", "s{", "tr", "y", "=~ /",
		"<<EOF", `<<"EOF"`, "<<'EOF'", `<<\EOF`, "<<~EOF", "<<`EOF`", ", <<",
		"<*.c>", "<STDIN>", "=pod", "=cut", "sub f (", ":lvalue", ":prototype(",
		"$'", "$main'v", "-s", "$h{s}", "=> 1", "/ 2", `"@{[ <<EOF ]}"`, "\n", utf8BOM + "=pod;\n",
	}
	for _, want := range constructs {
		if !strings.Contains(all, want) {
			t.Errorf("no generated case holds %q", want)
		}
	}
}
