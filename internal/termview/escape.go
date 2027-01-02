package termview

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Ludocius/creep/internal/report"
)

// Escape replaces non-printable runes and invalid UTF-8 with Go escape
// sequences; printable text, including backslashes, is left as is.
func Escape(s string) string {
	var b strings.Builder
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&b, `\x%02x`, s[0])
		case r == ' ' || unicode.IsPrint(r):
			b.WriteRune(r)
		case r < 0x100:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			fmt.Fprintf(&b, `\u%04x`, r)
		}
		s = s[size:]
	}
	return b.String()
}

// Location is a finding's path and line as the repository gives them, not
// escaped.
func Location(f report.Finding) string {
	if f.Line > 0 {
		return fmt.Sprintf("%s:%d", f.Path, f.Line)
	}
	return f.Path
}
