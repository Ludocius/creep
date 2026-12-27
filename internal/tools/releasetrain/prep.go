package main

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// The three README places a release changes (CONTRIBUTING.md, Releasing).
var (
	noteLine      = regexp.MustCompile("(?m)^> \\*\\*\\[`v[0-9.]+`\\]\\([^)]*\\) is released\\*\\*.*$")
	badge         = regexp.MustCompile(`\[!\[v[0-9.]+ progress\]\(https://img\.shields\.io/github/milestones/progress-percent/Ludocius/creep/[0-9]+\?label=v[0-9.]+\)\]\(https://github\.com/Ludocius/creep/milestone/[0-9]+\)`)
	milestoneLink = regexp.MustCompile(`\[v[0-9.]+ milestone\]\(https://github\.com/Ludocius/creep/milestone/[0-9]+\)`)

	minorTitle = regexp.MustCompile(`^v(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
	// commitType is the Conventional Commits start of a title, which means
	// nothing to a reader of the README.
	commitType = regexp.MustCompile(`^[a-z]+(?:\([^)]*\))?!?: `)
)

// highlights are the release-note labels (.github/release.yml) a user of
// creep notices, in that file's order; a pull request counts once.
var highlights = []struct {
	heading string
	labels  []string
}{
	{"Breaking", []string{"breaking"}},
	{"Security", []string{"security"}},
	{"Changes that affect results", []string{"affects-results"}},
	{"New", []string{"type/feature"}},
	{"Fixes", []string{"type/bug", "type/false-positive", "type/false-negative"}},
}

// maxTitle bounds a pull request title in the draft.
const maxTitle = 120

// draft writes the README.md of the release-prep pull request.
func draft(o options, gh github, version string, now time.Time) error {
	if o.out == "" {
		return errors.New("-out is not set")
	}
	readme, err := os.ReadFile(o.readme)
	if err != nil {
		return fmt.Errorf("read the README: %w", err)
	}
	m, err := gh.milestone(milestoneTitle(version))
	if err != nil {
		return err
	}
	issues, err := gh.milestoneIssues(m)
	if err != nil {
		return err
	}
	next, err := gh.nextMilestone(m.Title)
	if err != nil {
		return err
	}
	text, err := prepReadme(string(readme), releaseNote(version, issues, now), next)
	if err != nil {
		return err
	}
	if err := os.WriteFile(o.out, []byte(text), 0o600); err != nil { //nolint:gosec // G703: the workflow's own runner temp path
		return fmt.Errorf("write the drafted README: %w", err)
	}
	return nil
}

// prepReadme replaces the release note and moves the badge and the roadmap
// link to the next milestone; each must be there exactly once.
func prepReadme(readme, note string, next milestone) (string, error) {
	url := fmt.Sprintf("https://github.com/%s/milestone/%d", repo, next.Number)
	edits := []struct {
		what string
		re   *regexp.Regexp
		text string
	}{
		{"release note", noteLine, note},
		{"milestone badge", badge, fmt.Sprintf("[![%s progress](https://img.shields.io/github/milestones/progress-percent/%s/%d?label=%s)](%s)", next.Title, repo, next.Number, next.Title, url)},
		{"roadmap milestone link", milestoneLink, fmt.Sprintf("[%s milestone](%s)", next.Title, url)},
	}
	readme = strings.ReplaceAll(readme, "\r\n", "\n")
	for _, e := range edits {
		if n := len(e.re.FindAllString(readme, -1)); n != 1 {
			return "", fmt.Errorf("README.md has %d lines like its %s, want 1", n, e.what)
		}
		readme = e.re.ReplaceAllLiteralString(readme, e.text)
	}
	return readme, nil
}

// releaseNote drafts the README line .github/scripts/readme-release.sh
// wants, with the highlights of the milestone's merged pull requests.
func releaseNote(version string, issues []issue, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "> **[`%s`](https://github.com/%s/releases/tag/%s) is released** (%s).", version, repo, version, now.Format(time.DateOnly))
	used := map[int]bool{}
	for _, h := range highlights {
		var items []string
		for _, i := range issues {
			if i.PullRequest == nil || i.PullRequest.MergedAt == nil || i.has("skip-changelog") || !i.has(h.labels...) || used[i.Number] {
				continue
			}
			used[i.Number] = true
			items = append(items, fmt.Sprintf("%s (#%d)", plainTitle(i.Title), i.Number))
		}
		if len(items) > 0 {
			fmt.Fprintf(&b, " **%s:** %s.", h.heading, strings.Join(items, "; "))
		}
	}
	if len(used) == 0 {
		b.WriteString(" A maintenance release.")
	}
	minor := milestoneTitle(version)
	fmt.Fprintf(&b, " Every change: [%s Progress](https://github.com/%s/wiki/%s-Progress).", minor, repo, minor)
	return b.String()
}

// plainTitle makes a pull request title one line of plain text: a title is
// a contributor's text and must not add a link, HTML or a line to README.md.
func plainTitle(title string) string {
	title = commitType.ReplaceAllString(title, "")
	runes := []rune(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) || r == '`' {
			return -1
		}
		return r
	}, title))
	if len(runes) > maxTitle {
		runes = append(runes[:maxTitle], '…')
	}
	var b strings.Builder
	for _, r := range runes {
		if strings.ContainsRune(`\*_[]<>|~&`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	// GitHub links a bare URL or www. host on its own.
	return strings.NewReplacer("://", `:\//`, "www.", `www\.`).Replace(strings.TrimSpace(b.String()))
}

// nextMilestone is the lowest open vX.Y above current.
func (gh github) nextMilestone(current string) (milestone, error) {
	all, err := list[milestone](gh, "milestones?state=open")
	if err != nil {
		return milestone{}, err
	}
	var next milestone
	for _, m := range all {
		if minorTitle.MatchString(m.Title) && m.Number > 0 && above(m.Title, current) && (next.Title == "" || above(next.Title, m.Title)) {
			next = m
		}
	}
	if next.Title == "" {
		return milestone{}, fmt.Errorf("no open milestone after %s for the README badge; create it first", current)
	}
	return next, nil
}

// above reports whether the vX.Y title a is a later version than b.
func above(a, b string) bool {
	aMajor, aMinor := minorParts(a)
	bMajor, bMinor := minorParts(b)
	return aMajor > bMajor || (aMajor == bMajor && aMinor > bMinor)
}

func minorParts(title string) (major, minor int) {
	m := minorTitle.FindStringSubmatch(title)
	if m == nil {
		return -1, -1
	}
	major, _ = strconv.Atoi(m[1]) // the pattern bounds both to 9 digits
	minor, _ = strconv.Atoi(m[2])
	return major, minor
}
