package repofile

import "testing"

// TestGitIgnoreSize: Size counts what matching can cost: the patterns, the
// names a match walks (a run of "**" once, comments and blanks none),
// their bytes, the bytes of wildcard names ("**" not among them) and the
// longest name, so a caller can cap the cost, not only the pattern count.
func TestGitIgnoreSize(t *testing.T) {
	tests := []struct {
		data string
		want IgnoreSize
	}{
		{"", IgnoreSize{}},
		{"# comment\n\n", IgnoreSize{}},
		{"deps/\n", IgnoreSize{Rules: 1, Names: 1, Bytes: 4, LongestName: 4}},
		{"/a/**/**/b\n*.gen\n", IgnoreSize{Rules: 2, Names: 4, Bytes: 9, WildcardBytes: 5, LongestName: 5}},
		{"[Bb]in\nf?o\nlong-literal-name\n", IgnoreSize{Rules: 3, Names: 3, Bytes: 26, WildcardBytes: 9, LongestName: 17}},
		{"[bad\n[]a]\n!x/[[:lower:]]*\nok\\\n/lib**\n[g-a]\n", IgnoreSize{Unsupported: 6}},
	}
	for _, tt := range tests {
		if got := ParseGitIgnore(".", []byte(tt.data)).Size(); got != tt.want {
			t.Errorf("%q: Size = %+v, want %+v", tt.data, got, tt.want)
		}
	}
}

// TestIgnoreSizeAdd sums every count and keeps the longest name.
func TestIgnoreSizeAdd(t *testing.T) {
	s := IgnoreSize{Rules: 1, Names: 2, Bytes: 3, WildcardBytes: 1, LongestName: 9}
	s.Add(IgnoreSize{Rules: 1, Names: 1, Bytes: 4, WildcardBytes: 4, LongestName: 4})
	if want := (IgnoreSize{Rules: 2, Names: 3, Bytes: 7, WildcardBytes: 5, LongestName: 9}); s != want {
		t.Errorf("Add = %+v, want %+v", s, want)
	}
}
