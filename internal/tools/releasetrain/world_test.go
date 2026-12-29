package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const (
	testVersion = "v0.14.0"
	headSHA     = "1111111111111111111111111111111111111111" // main's head, green
	mergeSHA    = "2222222222222222222222222222222222222222" // the release-prep merge
	reviewedSHA = "5555555555555555555555555555555555555555" // what both reviews covered
	otherSHA    = "3333333333333333333333333333333333333333"
	tagObject   = "4444444444444444444444444444444444444444"
)

type obj = map[string]any

// world is the part of GitHub the train reads, as JSON objects by path.
// Paths the train must not need are absent, and reading one fails the test.
type world struct {
	t       *testing.T
	replies map[string]any // path under repos/Ludocius/creep/ -> object or []obj
	reads   []string
}

func (w *world) get(path string) ([]byte, error) {
	path = strings.TrimPrefix(path, "repos/Ludocius/creep/")
	w.reads = append(w.reads, path)
	v, ok := w.replies[path]
	if !ok {
		w.t.Errorf("unexpected read of %s", path)
		return nil, errNotFound
	}
	if err, ok := v.(error); ok {
		return nil, err
	}
	return json.Marshal(v)
}

func (w *world) github() github { return github{get: w.get} }

var errServer = errors.New("gh api: exit status 1: gh: Server Error (HTTP 502)")

const page1 = "per_page=100&page=1"

const (
	milestonesPath = "milestones?state=all&" + page1
	openMilestones = "milestones?state=open&" + page1
	issuesPath     = "issues?state=all&milestone=17&" + page1
	adminPath      = "collaborators/Ludocius/permission"
	tagsPath       = "git/matching-refs/tags/" + testVersion
	pullsPath      = "pulls?state=all&base=main&head=Ludocius:release-prep/" + testVersion + "&" + page1
	pullPath       = "pulls/900"
	mainPath       = "git/ref/heads/main"
	mergedByCommit = "commits/" + mergeSHA + "/pulls?" + page1
	releasePath    = "releases/tags/" + testVersion + "-rc.1"
	tagObjectPath  = "git/tags/" + tagObject
	pentestNotes   = "issues/801/comments?" + page1
	archNotes      = "issues/802/comments?" + page1
)

func runsPath(workflow, branch, sha string) string {
	return fmt.Sprintf("actions/workflows/%s/runs?event=push&branch=%s&head_sha=%s&per_page=100", workflow, branch, sha)
}

func comparePath(base, head string) string {
	return "compare/" + base + "..." + head + "?per_page=1"
}

var (
	headDiff  = comparePath(reviewedSHA, headSHA)
	mergeDiff = comparePath(reviewedSHA, mergeSHA)
)

// changes is GitHub's comparison of the reviewed commit with a later one
// that modified files.
func changes(files ...string) obj {
	list := []obj{}
	for _, f := range files {
		list = append(list, obj{"filename": f, "status": "modified"})
	}
	return obj{"status": "ahead", "merge_base_commit": obj{"sha": reviewedSHA}, "files": list}
}

func note(association, body string) obj {
	return obj{"author_association": association, "body": body}
}

func reviewNotes() []obj {
	return []obj{note("OWNER", "## Pentester review\n\nNo findings."), note("OWNER", "Closed.\r\n\r\nReviewed commit: "+reviewedSHA+"\r\n")}
}

var (
	headCI  = runsPath("ci.yml", "main", headSHA)
	mergeCI = runsPath("ci.yml", "main", mergeSHA)
	rcRun   = runsPath("release.yml", testVersion+"-rc.1", mergeSHA)
)

func runs(branch, sha string, conclusions ...string) obj {
	list := []obj{}
	for i, c := range conclusions {
		r := obj{"run_number": i + 1, "status": "completed", "conclusion": c, "event": "push", "head_branch": branch, "head_sha": sha}
		if c == "" {
			r["status"], r["conclusion"] = "in_progress", nil
		}
		list = append(list, r)
	}
	return obj{"workflow_runs": list}
}

func reviewIssue(number int, title string) obj {
	return obj{"number": number, "title": title, "state": "closed", "state_reason": "completed", "author_association": "OWNER"}
}

func mergedPull(number int, title string, labels ...string) obj {
	names := []obj{}
	for _, l := range labels {
		names = append(names, obj{"name": l})
	}
	return obj{"number": number, "title": title, "state": "closed", "author_association": "OWNER", "labels": names,
		"pull_request": obj{"merged_at": time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)}}
}

func goodIssues() []obj {
	return []obj{
		reviewIssue(801, "security: v0.14 release pentest"),
		reviewIssue(802, "docs: v0.14.0 architecture review"),
		mergedPull(803, "feat(scan): find `x` [here](https://evil.example) <b>", "type/feature"),
		mergedPull(804, "fix(cli)!: no hang", "type/bug", "breaking"),
		mergedPull(805, "chore(ci): tidy", "type/chore"),
		mergedPull(806, "fix: hidden", "type/bug", "skip-changelog"),
	}
}

func prepPR(state string) obj {
	p := obj{"number": 900, "state": state, "user": obj{"login": prepAuthor}, "merged_at": nil, "merge_commit_sha": otherSHA,
		"head": obj{"ref": "release-prep/" + testVersion, "repo": obj{"full_name": "Ludocius/creep"}}, "base": obj{"ref": "main"}}
	if state == "closed" {
		p["merged_at"], p["merged_by"], p["merge_commit_sha"] = "2026-12-27T00:00:00Z", obj{"login": "Ludocius"}, mergeSHA
	}
	return p
}

func ref(name, kind, sha string) obj {
	return obj{"ref": "refs/tags/" + name, "object": obj{"type": kind, "sha": sha}}
}

// newWorld is a version whose every precondition holds and which nothing
// has been done for: the next step is prep.
func newWorld(t *testing.T) *world {
	return &world{t: t, replies: map[string]any{
		adminPath:      obj{"permission": "admin"},
		milestonesPath: []obj{{"number": 3, "title": "v0.13", "state": "closed"}, {"number": 17, "title": "v0.14", "state": "closed", "open_issues": 0}, {"number": 18, "title": "v0.15", "state": "open"}},
		openMilestones: []obj{{"number": 30, "title": "v0.20", "state": "open"}, {"number": 18, "title": "v0.15", "state": "open"}, {"number": 2, "title": "later", "state": "open"}, {"number": 9, "title": "v0.9", "state": "open"}},
		issuesPath:     goodIssues(),
		pentestNotes:   reviewNotes(),
		archNotes:      reviewNotes(),
		headDiff:       changes(),
		tagsPath:       []obj{},
		pullsPath:      []obj{},
		mainPath:       obj{"ref": "refs/heads/main", "object": obj{"type": "commit", "sha": headSHA}},
		headCI:         runs("main", headSHA, "success"),
	}}
}

// merged moves w past the merge of the release-prep pull request, with
// ci.yml green on it: the next step is rc.
func merged(w *world) {
	w.replies[pullsPath] = []obj{prepPR("closed")}
	w.replies[pullPath] = prepPR("closed")
	w.replies[mergedByCommit] = []obj{prepPR("closed")}
	w.replies[mergeDiff] = changes("README.md", "AGENTS.md")
	w.replies[mergeCI] = runs("main", mergeSHA, "success")
}

// published moves w past the candidate's Release run: the next step is
// final.
func published(w *world) {
	merged(w)
	w.replies[tagsPath] = []obj{ref(testVersion+"-rc.1", "tag", tagObject)}
	w.replies[tagObjectPath] = obj{"object": obj{"type": "commit", "sha": mergeSHA}}
	w.replies[rcRun] = runs(testVersion+"-rc.1", mergeSHA, "success")
	w.replies[releasePath] = obj{"draft": false, "prerelease": true, "immutable": true}
}
