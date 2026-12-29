package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Ludocius/creep/internal/buildinfo"
)

const (
	stepNone  = "none"
	stepWait  = "wait"
	stepPrep  = "prep"
	stepRC    = "rc"
	stepFinal = "final"

	// candidate is the one release candidate the train tags; a release that
	// needs another is finished by hand (CONTRIBUTING.md, Releasing).
	candidate = "-rc.1"
)

// plan is the next step: open the release-prep pull request from sha, or
// create tag at sha.
type plan struct {
	step, version, tag, sha string
	why                     string // for the log
}

// isFinal reports whether version is a final release tag by the one shared
// grammar (#749).
func isFinal(version string) bool {
	return buildinfo.PushedTag(version) && !strings.Contains(version, "-")
}

// dispatched plans a version a maintainer typed in the dispatch form;
// checkout is the commit of main the workflow runs from.
func (gh github) dispatched(version, actor, checkout string) (plan, error) {
	if !isFinal(version) {
		return plan{}, errors.New("the version is not a final release tag such as v0.14.0")
	}
	if err := gh.requireAdmin(actor, "dispatched the release"); err != nil {
		return plan{}, err
	}
	return gh.next(version, checkout)
}

// resumed plans from the commit of a finished CI or Release run. Most
// commits on main are no release; only the merge of the App's release-prep
// pull request, by an admin, carries on what a maintainer dispatched.
func (gh github) resumed(sha string) (plan, error) {
	if !commitID.MatchString(sha) {
		return plan{}, errors.New("-sha is not a commit")
	}
	pulls, err := list[pull](gh, "commits/"+sha+"/pulls")
	if err != nil {
		return plan{}, err
	}
	for _, p := range pulls {
		if v := p.prepVersion(); v != "" && p.MergedAt != nil && p.MergeCommitSHA == sha {
			return gh.next(v, "")
		}
	}
	return plan{step: stepNone, why: sha + " is not the merge of a release-prep pull request"}, nil
}

// next checks the release gates and then finds the first step not done.
func (gh github) next(version, checkout string) (plan, error) {
	reviews, err := gh.reviewed(version)
	if err != nil {
		return plan{}, err
	}
	tags, err := gh.releaseTags(version)
	if err != nil {
		return plan{}, err
	}
	if _, ok := tags[version]; ok {
		return plan{}, fmt.Errorf("the tag %s already exists", version)
	}
	prep, err := gh.prepPull(version)
	switch {
	case err != nil:
		return plan{}, err
	case prep == nil:
		return gh.planPrep(version, checkout, tags, reviews)
	case prep.MergedAt == nil:
		return plan{step: stepWait, version: version, why: fmt.Sprintf("merge the release-prep pull request #%d; the release goes on by itself once ci.yml is green on the merge", prep.Number)}, nil
	}
	if prep.MergedBy == nil {
		return plan{}, fmt.Errorf("GitHub does not say who merged the release-prep pull request #%d", prep.Number)
	}
	if err := gh.requireAdmin(prep.MergedBy.Login, "merged the release-prep pull request"); err != nil {
		return plan{}, err
	}
	return gh.planTag(version, prep.MergeCommitSHA, tags, reviews)
}

// releaseTags returns the tags of version: the final one and its candidates.
func (gh github) releaseTags(version string) (map[string]gitRef, error) {
	refs, err := read[[]gitRef](gh, "git/matching-refs/tags/"+version)
	if err != nil {
		return nil, err
	}
	tags := map[string]gitRef{}
	for _, r := range refs {
		name := strings.TrimPrefix(r.Ref, "refs/tags/")
		// The match is by prefix: v0.1.1 also lists v0.1.10.
		if name == version || strings.HasPrefix(name, version+"-") {
			tags[name] = r
		}
	}
	return tags, nil
}

// prepPull returns the App's release-prep pull request for version, merged
// or still open, or nil. One closed without a merge does not count.
func (gh github) prepPull(version string) (*pull, error) {
	owner, _, _ := strings.Cut(repo, "/")
	pulls, err := list[pull](gh, "pulls?state=all&base=main&head="+owner+":"+prepBranch+version)
	if err != nil {
		return nil, err
	}
	number := 0
	for _, p := range pulls {
		if p.prepVersion() != version || (p.MergedAt == nil && p.State != "open") {
			continue
		}
		if number != 0 {
			return nil, fmt.Errorf("%s has two release-prep pull requests, #%d and #%d", version, number, p.Number)
		}
		number = p.Number
	}
	if number == 0 {
		return nil, nil
	}
	// The list does not say who merged it.
	p, err := read[pull](gh, fmt.Sprintf("pulls/%d", number))
	return &p, err
}

// planPrep opens the release-prep pull request from the commit of main the
// workflow checked out, which must be main's head and green.
func (gh github) planPrep(version, checkout string, tags map[string]gitRef, reviews []review) (plan, error) {
	if len(tags) > 0 {
		return plan{}, fmt.Errorf("a release candidate of %s is already tagged, without a release-prep pull request of the App", version)
	}
	main, err := read[gitRef](gh, "git/ref/heads/main")
	if err != nil {
		return plan{}, err
	}
	if !commitID.MatchString(checkout) || main.Object.SHA != checkout {
		return plan{}, errors.New("main moved since this run started; dispatch the release again")
	}
	if err := gh.requireCovered(reviews, checkout); err != nil {
		return plan{}, err
	}
	state, err := gh.pushRun("ci.yml", "main", checkout)
	if err != nil {
		return plan{}, err
	}
	if state != runGreen {
		return plan{}, fmt.Errorf("the ci.yml push run on main (%s) is missing, running or not green", checkout)
	}
	return plan{step: stepPrep, version: version, sha: checkout, why: "every precondition of " + version + " holds"}, nil
}

// planTag finds which tag goes next on sha, the merge of the release-prep
// pull request.
func (gh github) planTag(version, sha string, tags map[string]gitRef, reviews []review) (plan, error) {
	if !commitID.MatchString(sha) {
		return plan{}, errors.New("the release-prep pull request has no merge commit")
	}
	if err := gh.requireCovered(reviews, sha); err != nil {
		return plan{}, err
	}
	rc := version + candidate
	for name := range tags {
		if name != rc {
			return plan{}, fmt.Errorf("%s has a release candidate other than %s; finish this release by hand", version, rc)
		}
	}
	state, err := gh.pushRun("ci.yml", "main", sha)
	switch {
	case err != nil:
		return plan{}, err
	case state == runFailed:
		return plan{}, fmt.Errorf("the ci.yml push run on the release-prep merge %s is not green", sha)
	case state != runGreen:
		return plan{step: stepWait, version: version, why: "ci.yml has not finished on the release-prep merge " + sha}, nil
	}
	ref, tagged := tags[rc]
	if !tagged {
		return plan{step: stepRC, version: version, tag: rc, sha: sha, why: "ci.yml is green on the release-prep merge " + sha}, nil
	}
	return gh.planFinal(version, rc, sha, ref)
}

// planFinal allows the final tag only on the commit of a published
// candidate whose whole Release run succeeded.
func (gh github) planFinal(version, rc, sha string, ref gitRef) (plan, error) {
	commit, err := gh.tagCommit(ref)
	if err != nil {
		return plan{}, err
	}
	if commit != sha {
		return plan{}, fmt.Errorf("%s is not on the release-prep merge %s", rc, sha)
	}
	state, err := gh.pushRun("release.yml", rc, sha)
	switch {
	case err != nil:
		return plan{}, err
	case state == runFailed:
		return plan{}, fmt.Errorf("the Release run of %s did not succeed; re-run its failed jobs", rc)
	case state != runGreen:
		return plan{step: stepWait, version: version, why: "the Release run of " + rc + " has not finished: approve the release environment"}, nil
	}
	r, err := read[release](gh, "releases/tags/"+rc)
	if err != nil {
		return plan{}, err
	}
	if r.Draft || !r.Prerelease || !r.Immutable {
		return plan{}, fmt.Errorf("%s is not a published, immutable prerelease", rc)
	}
	return plan{step: stepFinal, version: version, tag: version, sha: sha, why: rc + " is published on " + sha}, nil
}
