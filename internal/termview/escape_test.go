package termview

import "testing"

func TestEscape(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain text", "plain text"},
		{`back\slash`, `back\slash`},
		{"esc\x1b[31m", `esc\x1b[31m`},
		{"bell\a nul\x00 del\x7f", `bell\x07 nul\x00 del\x7f`},
		{"csi\u009b", `csi\x9b`},
		{"bidi\u202e", `bidi\u202e`},
		{"invalid\xff", `invalid\xff`},
		{"tab\tnewline\n", `tab\x09newline\x0a`},
		{"ünïcode ok", "ünïcode ok"},
	}
	for _, tt := range tests {
		if got := Escape(tt.in); got != tt.want {
			t.Errorf("Escape(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
