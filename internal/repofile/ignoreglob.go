package repofile

import "strings"

// gitGlob checks one pattern name against the small grammar creep can
// match exactly as git does, and returns its path.Match form. Anything
// else is unsupported (v0.6 tester reviews: git and path.Match differ on
// "]" first in a class, "-" at its edges, reversed ranges, POSIX classes,
// escapes, and "**" beside other characters, which crosses directories
// in git): the caller then proves nothing from the file that holds it,
// so a git negation creep cannot read never turns into vendor. The
// grammar:
//
//   - "**" as a whole name (at the start, the end or between "/");
//   - otherwise printable ASCII (any byte but "\" in a name with no "*",
//     "?" or "["), where "*" and "?" match within the name and no "\",
//     "]" or "**" appears outside a class;
//   - classes "[...]", negated by a leading "!" or "^", of ASCII letters,
//     digits, "." and "_" and ascending ranges between letters or digits.
func gitGlob(name string) (string, bool) {
	if name == "**" {
		return name, true
	}
	if name == "" || strings.Contains(name, "**") {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c == '[':
			end, class, ok := gitClass(name, i)
			if !ok {
				return "", false
			}
			b.WriteString(class)
			i = end
		case c > 0x7e && !strings.ContainsAny(name, "*?["):
			b.WriteByte(c) // a wholly literal name compares bytes in both
		case c == '\\' || c == ']' || c < 0x20 || c > 0x7e:
			return "", false
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

// gitClass reads the class opening at name[i] and returns where it closes
// and its path.Match form; ok is false outside the grammar.
func gitClass(name string, i int) (end int, class string, ok bool) {
	j, negate := i+1, ""
	if j < len(name) && (name[j] == '!' || name[j] == '^') {
		j, negate = j+1, "^"
	}
	k := strings.IndexByte(name[j:], ']')
	if k <= 0 {
		return 0, "", false
	}
	body := name[j : j+k]
	for p := 0; p < len(body); p++ {
		switch {
		case p+2 < len(body) && body[p+1] == '-':
			if !isRangeEnd(body[p]) || !isRangeEnd(body[p+2]) || body[p] > body[p+2] || !sameKind(body[p], body[p+2]) {
				return 0, "", false
			}
			p += 2
		case !isClassChar(body[p]):
			return 0, "", false
		}
	}
	return j + k, "[" + negate + body + "]", true
}

func isClassChar(c byte) bool { return isRangeEnd(c) || c == '.' || c == '_' }

func isRangeEnd(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

// sameKind keeps a range inside one of lower case, upper case or digits,
// so it never spans the punctuation between them.
func sameKind(a, b byte) bool {
	kind := func(c byte) int {
		switch {
		case 'a' <= c && c <= 'z':
			return 0
		case 'A' <= c && c <= 'Z':
			return 1
		}
		return 2
	}
	return kind(a) == kind(b)
}

// trimUnescapedSpaces drops trailing spaces unless a backslash quotes one,
// as git does: a backslash quotes the byte after it, so `\\ ` is a quoted
// backslash and then a space to drop.
func trimUnescapedSpaces(line string) string {
	end := 0
	for i := 0; i < len(line); i++ {
		if line[i] == '\\' && i+1 < len(line) {
			i++
			end = i + 1
			continue
		}
		if line[i] != ' ' {
			end = i + 1
		}
	}
	return line[:end]
}
