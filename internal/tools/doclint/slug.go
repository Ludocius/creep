package main

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	atxHeading    = regexp.MustCompile(`^ {0,3}#{1,6}[ \t]+(.*?)[ \t#]*$`)
	setextUnder   = regexp.MustCompile(`^ {0,3}(?:=+|-+)[ \t]*$`)
	htmlAnchor    = regexp.MustCompile(`<a\s+(?:id|name)="([^"]+)"`)
	htmlTag       = regexp.MustCompile(`</?[A-Za-z][^>]*>`)
	linkInText    = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	emphasisOpen  = regexp.MustCompile(`(^|[^\p{L}\p{N}])_+`)
	emphasisClose = regexp.MustCompile(`_+([^\p{L}\p{N}]|$)`)
	slugDropRune  = regexp.MustCompile(`[^\p{L}\p{N}\p{M} _-]`)
)

// anchorsOf returns the anchors GitHub renders for doc: one slug per ATX or
// setext heading, de-duplicated as github-slugger does, plus explicit
// <a id|name> tags.
func anchorsOf(doc string) map[string]bool {
	anchors := map[string]bool{}
	for _, heading := range headingsOf(fencedBlock.ReplaceAllString(doc, "")) {
		base := headingSlug(heading)
		slug := base
		for n := 1; anchors[slug]; n++ {
			slug = fmt.Sprintf("%s-%d", base, n)
		}
		anchors[slug] = true
	}
	for _, m := range htmlAnchor.FindAllStringSubmatch(doc, -1) {
		anchors[strings.ToLower(m[1])] = true
	}
	return anchors
}

// headingsOf returns the text of every ATX heading and of every non-blank,
// non-table line underlined with = or - (setext).
func headingsOf(doc string) []string {
	lines := strings.Split(strings.ReplaceAll(doc, "\r\n", "\n"), "\n")
	var headings []string
	for i, line := range lines {
		if m := atxHeading.FindStringSubmatch(line); m != nil {
			headings = append(headings, m[1])
			continue
		}
		text := strings.TrimSpace(line)
		if i+1 < len(lines) && text != "" && !strings.HasPrefix(text, "|") &&
			!setextUnder.MatchString(line) && setextUnder.MatchString(lines[i+1]) {
			headings = append(headings, text)
		}
	}
	return headings
}

// headingSlug follows GitHub's rule on the rendered text: lowercase, drop
// punctuation but - and _, and turn each space into a hyphen.
func headingSlug(heading string) string {
	text := slugDropRune.ReplaceAllString(strings.ToLower(renderedText(heading)), "")
	return strings.ReplaceAll(text, " ", "-")
}

// renderedText approximates the heading as rendered: link text without its
// target, code spans verbatim, and outside code no HTML tags and no * or _
// emphasis markers (an underscore inside a word stays, as in snake_case).
func renderedText(heading string) string {
	text := linkInText.ReplaceAllString(heading, "$1")
	var out strings.Builder
	rest := text
	for {
		loc := codeSpan.FindStringIndex(rest)
		if loc == nil {
			out.WriteString(plainText(rest))
			return out.String()
		}
		out.WriteString(plainText(rest[:loc[0]]))
		out.WriteString(strings.Trim(rest[loc[0]:loc[1]], "`"))
		rest = rest[loc[1]:]
	}
}

func plainText(s string) string {
	s = strings.ReplaceAll(htmlTag.ReplaceAllString(s, ""), "*", "")
	return emphasisClose.ReplaceAllString(emphasisOpen.ReplaceAllString(s, "$1"), "$1")
}
