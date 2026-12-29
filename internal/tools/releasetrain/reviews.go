package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// reviewKinds are the per-version reviews (ADR 0004, ADR 0005). Each has an
// issue in the version's milestone titled "<version> <kind>".
var reviewKinds = []string{"release pentest", "architecture review"}

// maintainerRoles may open a review issue: anyone can open an issue here
// and close their own.
var maintainerRoles = []string{"OWNER", "MEMBER", "COLLABORATOR"}

// milestoneTitle is vX.Y, the milestone every patch of X.Y shares.
func milestoneTitle(version string) string {
	return version[:strings.LastIndex(version, ".")]
}

// reviewed refuses unless the version's milestone is closed with nothing
// open in it and both of its review issues are done and say which commit
// they covered, which it returns.
func (gh github) reviewed(version string) ([]review, error) {
	m, err := gh.milestone(milestoneTitle(version))
	if err != nil {
		return nil, err
	}
	if m.State != "closed" || m.OpenIssues != 0 {
		return nil, fmt.Errorf("the milestone %s is %s with %d open issues; it must be closed with none", m.Title, m.State, m.OpenIssues)
	}
	issues, err := gh.milestoneIssues(m)
	if err != nil {
		return nil, err
	}
	var done []review
	for _, kind := range reviewKinds {
		numbers, err := reviewDone(issues, version, kind)
		if err != nil {
			return nil, err
		}
		for _, n := range numbers {
			done = append(done, review{kind: kind, number: n})
		}
	}
	for i := range done {
		if done[i].sha, err = gh.reviewedCommit(done[i].kind, done[i].number); err != nil {
			return nil, err
		}
	}
	return done, nil
}

func (gh github) milestone(title string) (milestone, error) {
	all, err := list[milestone](gh, "milestones?state=all")
	if err != nil {
		return milestone{}, err
	}
	found := slices.DeleteFunc(all, func(m milestone) bool { return m.Title != title })
	if len(found) != 1 {
		return milestone{}, fmt.Errorf("want one milestone %s, found %d", title, len(found))
	}
	return found[0], nil
}

func (gh github) milestoneIssues(m milestone) ([]issue, error) {
	if m.Number <= 0 {
		return nil, errors.New("the milestone has no number")
	}
	return list[issue](gh, fmt.Sprintf("issues?state=all&milestone=%d", m.Number))
}

// reviewDone returns the version's maintainer's issues of that kind. It
// refuses unless there is one and every one was closed as completed. The title is
// the version and the kind, after at most a "type(scope): " prefix, so an
// issue about the review ("postpone the v0.14.0 release pentest") is not it.
func reviewDone(issues []issue, version, kind string) ([]int, error) {
	names := regexp.QuoteMeta(version)
	if minor, ok := strings.CutSuffix(version, ".0"); ok {
		names += "|" + regexp.QuoteMeta(minor)
	}
	title := regexp.MustCompile(`(?i)^(?:[a-z]+(?:\([^()]*\))?!?: )?(?:` + names + `) ` + kind + `$`)
	var found []int
	for _, i := range issues {
		if i.PullRequest != nil || !title.MatchString(i.Title) || !slices.Contains(maintainerRoles, i.Association) {
			continue
		}
		if i.State != "closed" || i.StateReason != "completed" {
			return nil, fmt.Errorf("the %s of %s, #%d, is not closed as completed", kind, version, i.Number)
		}
		found = append(found, i.Number)
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("the milestone %s has no issue titled %q opened by a maintainer", milestoneTitle(version), version+" "+kind)
	}
	return found, nil
}
