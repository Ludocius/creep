package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// reviewedPrefix starts the line of a comment that records which commit of
// main a review covered; the full commit ID follows.
const reviewedPrefix = "Reviewed commit:"

// looksRecorded finds a line meant as a record in another form: other case,
// bold, a list item, a quote, no colon. It is best effort, and also stops on
// prose that names a reviewed commit, which a new comment settles.
var looksRecorded = regexp.MustCompile(`(?i)reviewed.*commit.*(?::|[0-9a-f]{7})`)

// unreviewedFiles are the files the release-prep pull request edits after
// the reviews (ADR 0045); any other change after them needs a review.
var unreviewedFiles = []string{"README.md", "AGENTS.md"}

// review is a closed review issue and the commit its newest record names.
type review struct {
	kind   string
	number int
	sha    string
}

type comment struct {
	Body        string `json:"body"`
	Association string `json:"author_association"`
}

type comparison struct {
	Status    string `json:"status"`
	MergeBase struct {
		SHA string `json:"sha"`
	} `json:"merge_base_commit"`
	Files []changedFile `json:"files"`
}

type changedFile struct {
	Name   string `json:"filename"`
	Status string `json:"status"`
}

// reviewedCommit returns the commit the newest record on issue number names.
// Only a maintainer's comment counts: anyone can comment. A newest record
// that is not a commit is an error, never a reason to use an older one.
func (gh github) reviewedCommit(kind string, number int) (string, error) {
	comments, err := list[comment](gh, fmt.Sprintf("issues/%d/comments", number))
	if err != nil {
		return "", err
	}
	// GitHub lists an issue's comments oldest first.
	for _, c := range slices.Backward(comments) {
		if !slices.Contains(maintainerRoles, c.Association) {
			continue
		}
		records := recordedCommits(c.Body)
		if len(records) == 0 {
			continue
		}
		if len(records) > 1 || !commitID.MatchString(records[0]) {
			return "", fmt.Errorf("the newest %q line of the %s, #%d, is not exactly that and one full commit ID; add a new comment", reviewedPrefix, kind, number)
		}
		return records[0], nil
	}
	return "", fmt.Errorf("the %s, #%d, has no maintainer's comment with a line %q and the commit it covered", kind, number, reviewedPrefix)
}

// recordedCommits returns what follows reviewedPrefix on each line of body
// that starts with it, and the whole of a line that only looks like a record,
// which names no commit: skipping it would fall back to an older record.
func recordedCommits(body string) []string {
	var records []string
	for line := range strings.Lines(body) {
		line = strings.TrimSpace(line)
		if record, ok := strings.CutPrefix(line, reviewedPrefix); ok {
			records = append(records, strings.TrimSpace(record))
		} else if looksRecorded.MatchString(line) {
			records = append(records, line)
		}
	}
	return records
}

// requireCovered refuses unless each review covered an ancestor of sha, or
// sha itself, and only unreviewedFiles were edited between the two.
func (gh github) requireCovered(reviews []review, sha string) error {
	if len(reviews) == 0 {
		return errors.New("no review says which commit it covered")
	}
	for _, r := range reviews {
		// One commit a page: only the files are read, and they come whole on
		// the first page.
		c, err := read[comparison](gh, fmt.Sprintf("compare/%s...%s?per_page=1", r.sha, sha))
		if err != nil {
			return fmt.Errorf("the commit the %s, #%d, covered: %w", r.kind, r.number, err)
		}
		if (c.Status != "ahead" && c.Status != "identical") || c.MergeBase.SHA != r.sha {
			return fmt.Errorf("the %s, #%d, covered %s, which is not an ancestor of %s", r.kind, r.number, r.sha, sha)
		}
		if c.Files == nil {
			return fmt.Errorf("GitHub does not say what changed between %s and %s", r.sha, sha)
		}
		if name, ok := unreviewed(c.Files); ok {
			return fmt.Errorf("%s changed after %s, the commit the %s, #%d, covered; review the later changes and record the new commit there", name, r.sha, r.kind, r.number)
		}
	}
	return nil
}

// unreviewed returns the first change a review had to cover. GitHub lists at
// most 300 files, which cannot hide one: more than the allowed names always
// holds another name. A file added, removed or renamed is not an edit.
func unreviewed(files []changedFile) (string, bool) {
	for _, f := range files {
		if f.Status != "modified" || !slices.Contains(unreviewedFiles, f.Name) {
			return f.Name, true
		}
	}
	return "", false
}
