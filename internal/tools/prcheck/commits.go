package main

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// commit is one record of git log -z --format='%H %P%n%B'.
type commit struct {
	sha     string
	merge   bool
	message string
}

var commitID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// parseCommits splits git's NUL-separated records; a record whose header is
// not an object ID fails, so a wrong format cannot pass as no commits.
func parseCommits(data string) ([]commit, error) {
	var commits []commit
	for _, rec := range strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\x00") {
		rec = strings.TrimLeft(rec, "\n")
		if rec == "" {
			continue
		}
		header, message, _ := strings.Cut(rec, "\n")
		ids := strings.Fields(header)
		if len(ids) == 0 || !commitID.MatchString(ids[0]) {
			return nil, fmt.Errorf("commit record %q has no object ID", header)
		}
		commits = append(commits, commit{sha: ids[0], merge: len(ids) > 2, message: message})
	}
	return commits, nil
}

// signoffProblems names each commit without a Signed-off-by trailer. The
// count must match the event's, so a shallow or wrong range fails closed
// instead of checking fewer commits. Merge commits are skipped because
// GitHub's "Update branch" merges carry no sign-off. A conflict resolution
// inside one is not signed off: a residual left to review; the squash merge
// to main has the checked title and GitHub's signature.
func signoffProblems(commits []commit, want int) ([]string, error) {
	if want <= 0 {
		return nil, errors.New("event has no commit count")
	}
	if len(commits) != want {
		return nil, fmt.Errorf("listed %d commits, the pull request has %d: fetch the whole history", len(commits), want)
	}
	var problems []string
	for _, c := range commits {
		if !c.merge && !hasSignoff(c.message) {
			problems = append(problems, fmt.Sprintf("commit %s has no Signed-off-by trailer: sign off with git commit -s or git rebase --signoff", c.sha))
		}
	}
	return problems, nil
}

// hasSignoff looks only in the last paragraph, where git keeps trailers, so
// a sign-off quoted in the body does not count.
func hasSignoff(message string) bool {
	paragraphs := strings.Split(strings.TrimSpace(message), "\n\n")
	for _, line := range strings.Split(paragraphs[len(paragraphs)-1], "\n") {
		key, value, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(key, "Signed-off-by") && strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}
