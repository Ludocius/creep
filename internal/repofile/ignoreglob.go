package repofile

import (
	"path"
	"strings"
)

// gitGlob turns one pattern name from git's wildmatch syntax into
// path.Match's, or reports false when path.Match would not read it as git
// does (v0.6 tester review): git takes "]" first in a class, "-" first or
// last, POSIX classes such as [:lower:] and "[!" for negation, where
// path.Match refuses or reads them otherwise. Such a pattern is not
// matched at all, and the caller proves nothing from the file that holds
// it, so a git negation creep cannot read never turns into vendor.
func gitGlob(name string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		switch name[i] {
		case '\\':
			if i+1 == len(name) {
				return "", false // git: a trailing backslash never matches
			}
			b.WriteString(name[i : i+2])
			i++
		case '[':
			end, class, ok := gitClass(name, i)
			if !ok {
				return "", false
			}
			b.WriteString(class)
			i = end
		default:
			b.WriteByte(name[i])
		}
	}
	glob := b.String()
	if _, err := path.Match(glob, ""); err != nil {
		return "", false
	}
	return glob, true
}

// gitClass reads the bracket class opening at name[i] and returns where it
// closes and its path.Match form. Only the forms both read alike pass: no
// "]" or "-" first or last, no "[" (POSIX classes) or backslash inside, no
// byte outside ASCII (git matches bytes, path.Match runes), a closing "]".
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
	if strings.ContainsAny(body, `[\`) || body[0] == '-' || body[len(body)-1] == '-' || !isASCIIText(body) {
		return 0, "", false
	}
	return j + k, "[" + negate + body + "]", true
}

func isASCIIText(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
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
