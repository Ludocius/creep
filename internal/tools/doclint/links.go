package main

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"strings"
)

var (
	fencedBlock = regexp.MustCompile("(?ms)^ {0,3}(```|~~~).*?^ {0,3}(```|~~~)[^\n]*$")
	codeSpan    = regexp.MustCompile("`+[^`]*`+")
	inlineLink  = regexp.MustCompile(`\]\(\s*<?([^()<>\s]+)>?(?:\s+"[^"]*")?\s*\)`)
	refLinkDef  = regexp.MustCompile(`(?m)^ {0,3}\[[^\]]+\]:\s*<?(\S+?)>?(?:\s|$)`)
	urlScheme   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
)

// proseOf drops fenced blocks and code spans: text in them is code, not links.
func proseOf(doc string) string {
	return codeSpan.ReplaceAllString(fencedBlock.ReplaceAllString(doc, ""), "")
}

// linkTargets returns every relative link target in doc, schemes skipped.
func linkTargets(doc string) []string {
	prose := proseOf(doc)
	var targets []string
	for _, re := range []*regexp.Regexp{inlineLink, refLinkDef} {
		for _, m := range re.FindAllStringSubmatch(prose, -1) {
			if !urlScheme.MatchString(m[1]) {
				targets = append(targets, m[1])
			}
		}
	}
	return targets
}

func linkProblems(fsys fs.FS, docs map[string]string) []string {
	var problems []string
	for _, name := range sortedKeys(docs) {
		for _, target := range linkTargets(docs[name]) {
			if p := checkLink(fsys, docs, name, target); p != "" {
				problems = append(problems, fmt.Sprintf("%s: link %q %s", name, target, p))
			}
		}
	}
	return problems
}

// checkLink resolves target from doc and returns why it is broken, or "".
func checkLink(fsys fs.FS, docs map[string]string, doc, target string) string {
	file, anchor, _ := strings.Cut(target, "#")
	resolved := doc
	if file != "" {
		resolved = path.Join(path.Dir(doc), file)
	}
	if resolved == ".." || strings.HasPrefix(resolved, "../") || path.IsAbs(file) {
		return "leaves the repository"
	}
	if _, loaded := docs[resolved]; !loaded && !docExists(fsys, resolved) {
		return "names a missing file"
	}
	if anchor == "" || !strings.HasSuffix(resolved, ".md") {
		return ""
	}
	return checkAnchor(fsys, docs, resolved, anchor)
}

func checkAnchor(fsys fs.FS, docs map[string]string, file, anchor string) string {
	text, ok := docs[file]
	if !ok {
		data, err := readBoundedFile(fsys, file)
		if err != nil {
			return "names an unreadable file"
		}
		text = string(data)
	}
	if anchorsOf(text)[strings.ToLower(anchor)] {
		return ""
	}
	return "names a missing anchor"
}
