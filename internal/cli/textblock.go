package cli

import (
	"fmt"
	"strings"
	"unicode"
)

const (
	blockWidth = 100 // columns no line passes, but for a path longer itself
	minBlock   = 30  // a narrower terminal wraps the lines itself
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
// wrapped at the terminal's width, or blockWidth on a wider one, so the
// terminal itself wraps nothing to column 0 but a path. Text it wraps must
// already be escaped; a row's path is escaped here.
type textBlock struct {
	palette
	width int
	b     strings.Builder
}

func newTextBlock(color bool, columns int) textBlock {
	return textBlock{palette: palette{on: color}, width: min(max(columns, minBlock), blockWidth)}
}

func (t *textBlock) line(s string) { t.b.WriteString(s + "\n") }
func (t *textBlock) blank()        { t.b.WriteByte('\n') }

func (t *textBlock) field(label, text string) { t.mark(label, "", "", text) }

// mark is a labeled field that starts with colored words, short enough to
// stay on its first line.
func (t *textBlock) mark(label, words, color, rest string) {
	for i, l := range wrap(words+rest, t.width-labelWidth) {
		if i == 0 {
			l = t.paint(words, color) + strings.TrimPrefix(l, words)
		}
		t.line(pad(label, labelWidth) + l)
		label = ""
	}
}

func (t *textBlock) indented(n int, text string) {
	for _, l := range wrap(text, t.width-n) {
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
		used := rowIndent + max(widest(paths[i]), pathPad) + 4 + columns(rest)
		line := indent + path + strings.Repeat(" ", max(pathPad-columns(paths[i]), 0)+4) + rest
		switch {
		case used > t.width:
			t.line(indent + path)
			t.indented(noteIndent, strings.TrimRight(rest+"  "+notes, " "))
		case notes == "" || used+2+widest(notes) <= t.width:
			t.line(strings.TrimRight(line+"  "+notes, " "))
		default:
			t.line(line)
			t.indented(noteIndent, notes)
		}
	}
}

// safePath escapes a repository path for a row. Every space prints as \x20:
// a run of them could imitate columns, and a terminal wraps a long path
// where it likes, so a tail with spaces could imitate a line of the summary.
func safePath(p string) string { return strings.ReplaceAll(visibleText(p), " ", `\x20`) }

// visibleText is escapeControl that also escapes the runes Unicode calls
// printable but terminals draw as nothing or as a blank: those it lists as
// ignorable (Hangul fillers, variation selectors) and the symbols that are
// empty by design: the blank Braille pattern, the null notehead and the two
// blank Egyptian hieroglyphs.
func visibleText(s string) string {
	var b strings.Builder
	for _, r := range escapeControl(s) {
		if unicode.In(r, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) ||
			r == 0x2800 || r == 0x1d159 || r == 0x13441 || r == 0x13442 {
			fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// columns is the cells s takes in most terminals, for aligning rows: every
// rune from the first wide block on counts two.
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

// widest is the most cells s takes in any terminal: some draw every rune
// outside ASCII two wide. Lines are broken by it.
func widest(s string) int {
	n := 0
	for _, r := range s {
		n += widestRune(r)
	}
	return n
}

func widestRune(r rune) int {
	if r > unicode.MaxASCII {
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
		w := widest(word)
		if used > 0 && used+1+w > width {
			lines, line, used = append(lines, line), "", 0
		}
		if used > 0 {
			line, used = line+" ", used+1
		}
		for w > width {
			head := cutColumns(word, width)
			lines, word = append(lines, head), word[len(head):]
			w = widest(word)
		}
		line, used = line+word, used+w
	}
	return append(lines, line)
}

// cutColumns is the longest prefix of s within width columns.
func cutColumns(s string, width int) string {
	used := 0
	for i, r := range s {
		used += widestRune(r)
		if used > width {
			return s[:i]
		}
	}
	return s
}
