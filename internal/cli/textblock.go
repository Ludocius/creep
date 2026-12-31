package cli

import "strings"

const (
	blockWidth = 100 // columns no line passes, but for a path longer itself
	labelWidth = 10
	rowIndent  = 2
	noteIndent = 6
	maxPathPad = 60 // a longer path does not push its neighbours' columns
)

// The colors of the terminal look, picked for contrast on dark and light
// backgrounds (#809). Words or marks always carry the meaning too.
const (
	blue  = "\x1b[38;5;32m"
	green = "\x1b[1;38;5;28m"
	red   = "\x1b[1;38;5;196m"
	dim   = "\x1b[2m"
	reset = "\x1b[0m"
)

// palette colors text, or leaves it as it is when off.
type palette struct{ on bool }

func (p palette) paint(text, color string) string {
	if !p.on || color == "" || text == "" {
		return text
	}
	return color + text + reset
}

// textBlock builds the summary's lines: labeled fields and aligned rows,
// wrapped at blockWidth. Text it wraps must already be escaped; a row's
// path is escaped here.
type textBlock struct {
	palette
	b strings.Builder
}

func (t *textBlock) line(s string) { t.b.WriteString(s + "\n") }
func (t *textBlock) blank()        { t.b.WriteByte('\n') }

func (t *textBlock) field(label, text string) { t.mark(label, "", "", text) }

// mark is a labeled field that starts with colored words, short enough to
// stay on its first line.
func (t *textBlock) mark(label, words, color, rest string) {
	for i, l := range wrap(words+rest, blockWidth-labelWidth) {
		if i == 0 {
			l = t.paint(words, color) + strings.TrimPrefix(l, words)
		}
		t.line(pad(label, labelWidth) + l)
		label = ""
	}
}

func (t *textBlock) indented(n int, text string) {
	for _, l := range wrap(text, blockWidth-n) {
		t.line(strings.Repeat(" ", n) + l)
	}
}

// row is one entry of a list: a path from the scanned repository, IDs, and
// notes, already escaped. color is the path's.
type row struct {
	path, class, id string
	notes           []string
	color           string
}

// rows aligns the entries that fit a line. A path too long for that gets a
// line of its own, always indented, so no name can pose as a verdict line.
func (t *textBlock) rows(rows []row) {
	paths := make([]string, len(rows))
	pathPad, classPad := 0, 0
	for i, r := range rows {
		paths[i] = safePath(r.path)
		if w := columns(paths[i]); w <= maxPathPad {
			pathPad = max(pathPad, w)
		}
		if r.id != "" {
			classPad = max(classPad, columns(r.class))
		}
	}
	indent := strings.Repeat(" ", rowIndent)
	for i, r := range rows {
		path := t.paint(paths[i], r.color)
		rest := strings.TrimRight(pad(r.class, classPad)+"  "+r.id, " ")
		notes := strings.Join(r.notes, "; ")
		used := rowIndent + max(columns(paths[i]), pathPad) + 4 + columns(rest)
		line := indent + path + strings.Repeat(" ", max(pathPad-columns(paths[i]), 0)+4) + rest
		switch {
		case used > blockWidth:
			t.line(indent + path)
			t.indented(noteIndent, strings.TrimRight(rest+"  "+notes, " "))
		case notes == "" || used+2+columns(notes) <= blockWidth:
			t.line(strings.TrimRight(line+"  "+notes, " "))
		default:
			t.line(line)
			t.indented(noteIndent, notes)
		}
	}
}

// safePath escapes a repository path for a row. Spaces print as \x20 where
// they could draw something that is not there: in a run of two or more,
// which could imitate columns, and in a path the terminal has to wrap,
// which could imitate a line.
func safePath(p string) string {
	p = escapeControl(p)
	if columns(p)+rowIndent > blockWidth {
		return strings.ReplaceAll(p, " ", `\x20`)
	}
	for strings.Contains(p, "  ") {
		p = strings.ReplaceAll(p, "  ", `\x20\x20`)
	}
	return p
}

// columns is at least the cells s takes: every rune from the first wide
// block on counts two, so no line is wider than it was measured.
func columns(s string) int {
	n := 0
	for _, r := range s {
		n += runeColumns(r)
	}
	return n
}

func runeColumns(r rune) int {
	if r >= 0x1100 {
		return 2
	}
	return 1
}

func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(width-columns(s), 0))
}

// wrap breaks text into lines of at most width columns at its spaces, and
// inside a word only when the word alone is wider.
func wrap(text string, width int) []string {
	var lines []string
	line, used := "", 0
	for _, word := range strings.Fields(text) {
		w := columns(word)
		if used > 0 && used+1+w > width {
			lines, line, used = append(lines, line), "", 0
		}
		if used > 0 {
			line, used = line+" ", used+1
		}
		for w > width {
			head := cutColumns(word, width)
			lines, word = append(lines, head), word[len(head):]
			w = columns(word)
		}
		line, used = line+word, used+w
	}
	return append(lines, line)
}

// cutColumns is the longest prefix of s within width columns.
func cutColumns(s string, width int) string {
	used := 0
	for i, r := range s {
		used += runeColumns(r)
		if used > width {
			return s[:i]
		}
	}
	return s
}
