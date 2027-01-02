package termview

import "strings"

// bannerWidth is the columns the banner needs; a narrower terminal gets
// none rather than a wrapped one.
const bannerWidth = 53

// bannerLetters are the letters of creep, five rows of four cells each.
var bannerLetters = map[rune][5]string{
	'c': {"1111", "1000", "1000", "1000", "1111"},
	'r': {"1111", "1001", "1111", "1010", "1001"},
	'e': {"1111", "1000", "1110", "1000", "1111"},
	'p': {"1111", "1001", "1111", "1000", "1000"},
}

// Banner is the word creep in large letters over its tagline and version, or
// "" where it may not be drawn or does not fit.
func Banner(style Style, version string) string {
	if !style.Live || style.Width < bannerWidth {
		return ""
	}
	p := palette{on: style.Color}
	cell := "##"
	if style.Unicode {
		cell = "██"
	}
	var b strings.Builder
	for y := range 5 {
		line := " "
		for _, letter := range "creep" {
			color := blue
			if letter == 'e' {
				color = green
			}
			cells := strings.NewReplacer("1", cell, "0", "  ").Replace(bannerLetters[letter][y])
			line += " " + p.paint(cells, color) + " "
		}
		b.WriteString(strings.TrimRight(line, " ") + "\n")
	}
	b.WriteString("\n  finds the flaws hiding in your code    " + p.paint(Escape(version), dim) + "\n\n")
	return b.String()
}
