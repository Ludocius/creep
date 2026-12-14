package discover

import "testing"

// #624 A2: skipSpace and backSpace skip the same whitespace, ASCII and
// the UTF-8 forms of .NET's other whitespace, and stop at anything else,
// a cut or invalid form included.
func TestSkipSpace(t *testing.T) {
	tests := []struct {
		name, text string
		want       int // bytes of leading whitespace
	}{
		{"none", "x", 0},
		{"empty", "", 0},
		{"ascii", " \t\n\r\v\fx", 6},
		{"nbsp", "\u00a0x", 2},
		{"next line", "\u0085x", 2},
		{"em space", "\u2003x", 3},
		{"ideographic", "\u3000\u3000x", 6},
		{"mixed", " \u2028\u2029\u202f\u205f\u1680\u200a x", 20},
		{"cut wide space", "\xe2\x80", 0},
		{"zero width space", "\u200bx", 0},
		{"other non-ASCII", "\u00e9x", 0},
		{"byte order mark", "\ufeffx", 0},
	}
	for _, tt := range tests {
		text := []byte(tt.text)
		if got := skipSpace(text, 0); got != tt.want {
			t.Errorf("%s: skipSpace = %d, want %d", tt.name, got, tt.want)
		}
		run := append([]byte("y"), text[:tt.want]...)
		if got := backSpace(run, len(run)); got != 1 {
			t.Errorf("%s: backSpace = %d, want 1", tt.name, got)
		}
	}
}
