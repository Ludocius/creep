package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

const (
	repo = "Ludocius/creep"
	// prepAuthor is the release App's bot account (ADR 0040): only a
	// release-prep pull request it opened carries a release on.
	prepAuthor = "creep-release-packages[bot]"
	// prepBranch starts the App's branch; the version follows. It is outside
	// release/*, which only admins write.
	prepBranch = "release-prep/"
	// perPage is GitHub's largest page; maxPages bounds a list that never ends.
	perPage  = 100
	maxPages = 50
)

var errNotFound = errors.New("not found")

// github reads the repository; get takes a path of GitHub's REST API.
type github struct {
	get func(path string) ([]byte, error)
}

// ghAPI reads path with the gh CLI and the token in GH_TOKEN.
func ghAPI(path string) ([]byte, error) {
	var stderr bytes.Buffer
	cmd := exec.Command("gh", "api", path) //nolint:gosec // G204: a fixed program; path is built from validated values
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	if strings.Contains(stderr.String(), "(HTTP 404)") {
		return nil, errNotFound
	}
	msg := stderr.String()
	return nil, fmt.Errorf("gh api: %w: %s", err, msg[:min(len(msg), 200)])
}

// read decodes the object at path, relative to the repository.
func read[T any](gh github, path string) (T, error) {
	var v T
	data, err := gh.get("repos/" + repo + "/" + path)
	if err != nil {
		return v, fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(data, &v); err != nil {
		return v, fmt.Errorf("decode %s: %w", path, err)
	}
	return v, nil
}

// list decodes every page of the array at path, so an item on a later page,
// an open review issue say, is never missed.
func list[T any](gh github, path string) ([]T, error) {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	var all []T
	for page := 1; page <= maxPages; page++ {
		items, err := read[[]T](gh, fmt.Sprintf("%s%sper_page=%d&page=%d", path, sep, perPage, page))
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if len(items) < perPage {
			return all, nil
		}
	}
	return nil, fmt.Errorf("read %s: more than %d pages", path, maxPages)
}

type milestone struct {
	Number     int    `json:"number"`
	Title      string `json:"title"`
	State      string `json:"state"`
	OpenIssues int    `json:"open_issues"`
}

type user struct {
	Login string `json:"login"`
}

type issue struct {
	Number      int    `json:"number"`
	Title       string `json:"title"`
	State       string `json:"state"`
	StateReason string `json:"state_reason"`
	Association string `json:"author_association"`
	Labels      []struct {
		Name string `json:"name"`
	} `json:"labels"`
	PullRequest *struct {
		MergedAt *time.Time `json:"merged_at"`
	} `json:"pull_request"`
}

func (i issue) has(labels ...string) bool {
	for _, l := range i.Labels {
		for _, want := range labels {
			if l.Name == want {
				return true
			}
		}
	}
	return false
}

type pull struct {
	Number         int        `json:"number"`
	State          string     `json:"state"`
	User           user       `json:"user"`
	MergedAt       *time.Time `json:"merged_at"`
	MergedBy       *user      `json:"merged_by"` // only on a single pull request
	MergeCommitSHA string     `json:"merge_commit_sha"`
	Head           struct {
		Ref  string `json:"ref"`
		Repo *struct {
			FullName string `json:"full_name"`
		} `json:"repo"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
	} `json:"base"`
}

// prepVersion returns the version a release-prep pull request prepares, or
// "" when the App did not open it from this repository into main.
func (p pull) prepVersion() string {
	version, ok := strings.CutPrefix(p.Head.Ref, prepBranch)
	if !ok || !isFinal(version) || p.User.Login != prepAuthor || p.Base.Ref != "main" ||
		p.Head.Repo == nil || p.Head.Repo.FullName != repo {
		return ""
	}
	return version
}

type gitRef struct {
	Ref    string `json:"ref"`
	Object struct {
		Type string `json:"type"`
		SHA  string `json:"sha"`
	} `json:"object"`
}

type workflowRun struct {
	Number     int    `json:"run_number"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	Event      string `json:"event"`
	Branch     string `json:"head_branch"`
	SHA        string `json:"head_sha"`
}

type release struct {
	Draft      bool `json:"draft"`
	Prerelease bool `json:"prerelease"`
	Immutable  bool `json:"immutable"`
}

var (
	commitID = regexp.MustCompile(`^[0-9a-f]{40}$`)
	login    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
)

// requireAdmin refuses unless who is a repository admin, the role that may
// create v* tags by hand (release-tag-creation).
func (gh github) requireAdmin(who, did string) error {
	if !login.MatchString(who) {
		return fmt.Errorf("whoever %s has no login of a person", did)
	}
	p, err := read[struct {
		Permission string `json:"permission"`
	}](gh, "collaborators/"+who+"/permission")
	if err != nil {
		return err
	}
	if p.Permission != "admin" {
		return fmt.Errorf("%s %s but is not an admin of %s", who, did, repo)
	}
	return nil
}

type runState int

const (
	runMissing runState = iota
	runPending
	runFailed
	runGreen
)

// pushRun is the state of the newest run of workflow that a push of branch
// (a tag, for release.yml) started at sha.
func (gh github) pushRun(workflow, branch, sha string) (runState, error) {
	reply, err := read[struct {
		Runs []workflowRun `json:"workflow_runs"`
	}](gh, fmt.Sprintf("actions/workflows/%s/runs?event=push&branch=%s&head_sha=%s&per_page=%d", workflow, branch, sha, perPage))
	if err != nil {
		return runMissing, err
	}
	newest := workflowRun{Number: -1}
	for _, r := range reply.Runs {
		if r.Event == "push" && r.Branch == branch && r.SHA == sha && r.Number > newest.Number {
			newest = r
		}
	}
	switch {
	case newest.Number < 0:
		return runMissing, nil
	case newest.Status != "completed":
		return runPending, nil
	case newest.Conclusion != "success":
		return runFailed, nil
	}
	return runGreen, nil
}

// tagCommit is the commit a tag names, through its tag object when it is an
// annotated one.
func (gh github) tagCommit(r gitRef) (string, error) {
	if r.Object.Type == "commit" {
		return r.Object.SHA, nil
	}
	t, err := read[gitRef](gh, "git/tags/"+r.Object.SHA)
	if err != nil {
		return "", err
	}
	if t.Object.Type != "commit" {
		return "", fmt.Errorf("%s does not name a commit", r.Ref)
	}
	return t.Object.SHA, nil
}
