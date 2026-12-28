package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var testNow = time.Date(2027, 1, 5, 23, 0, 0, 0, time.UTC)

// runTrain runs the command on w and returns its exit code, its log and
// what it wrote for the workflow's later jobs.
func runTrain(t *testing.T, w *world, o options) (code int, log, output string) {
	t.Helper()
	dir := t.TempDir()
	o.output = filepath.Join(dir, "output")
	o.readme, o.out = filepath.Join("..", "..", "..", "README.md"), filepath.Join(dir, "README.md")
	if o.ref == "" {
		o.ref = "refs/heads/main"
	}
	o.checkout = headSHA
	var buf bytes.Buffer
	code = run(o, w.github(), testNow, &buf)
	data, err := os.ReadFile(o.output)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return code, buf.String(), string(data)
}

var dispatchOptions = options{version: testVersion, actor: "Ludocius"}

// The steps of one release in order, by dispatch and by the run that ends
// each one, so a dispatch always resumes where the train stopped.
func TestTrainSteps(t *testing.T) {
	resume := options{sha: mergeSHA}
	rcOut := "step=rc\nversion=v0.14.0\ntag=v0.14.0-rc.1\nsha=" + mergeSHA + "\n"
	finalOut := "step=final\nversion=v0.14.0\ntag=v0.14.0\nsha=" + mergeSHA + "\n"
	waitOut := "step=wait\nversion=v0.14.0\ntag=\nsha=\n"
	tests := []struct {
		name  string
		world func(*world)
		o     options
		want  string
		log   string
	}{
		{"dispatch opens the prep pull request", func(*world) {}, dispatchOptions, "step=prep\nversion=v0.14.0\ntag=\nsha=" + headSHA + "\n", "every precondition"},
		{"a prep pull request closed unmerged is ignored", func(w *world) {
			p := prepPR("open")
			p["state"] = "closed"
			w.replies[pullsPath] = []obj{p}
		}, dispatchOptions, "step=prep\nversion=v0.14.0\ntag=\nsha=" + headSHA + "\n", "every precondition"},
		{"a look-alike pull request is ignored", func(w *world) {
			p := prepPR("closed")
			p["user"] = obj{"login": "someone"}
			w.replies[pullsPath] = []obj{p}
		}, dispatchOptions, "step=prep\nversion=v0.14.0\ntag=\nsha=" + headSHA + "\n", "every precondition"},
		{"a longer version's tag is another version", func(w *world) { w.replies[tagsPath] = []obj{ref("v0.14.01", "commit", otherSHA)} }, dispatchOptions, "step=prep\nversion=v0.14.0\ntag=\nsha=" + headSHA + "\n", "every precondition"},
		{"open prep pull request waits for the merge", func(w *world) {
			w.replies[pullsPath], w.replies[pullPath] = []obj{prepPR("open")}, prepPR("open")
		}, dispatchOptions, waitOut, "merge the release-prep pull request #900"},
		{"green merge tags the candidate there", merged, resume, rcOut, "ci.yml is green"},
		{"dispatch resumes at the candidate", merged, dispatchOptions, rcOut, "ci.yml is green"},
		{"merge still in CI waits", func(w *world) { merged(w); w.replies[mergeCI] = runs("main", mergeSHA, "") }, dispatchOptions, waitOut, "ci.yml has not finished"},
		{"re-run of a failed CI counts", func(w *world) { merged(w); w.replies[mergeCI] = runs("main", mergeSHA, "failure", "success") }, resume, rcOut, "ci.yml is green"},
		{"candidate waiting for the approval waits", func(w *world) { published(w); w.replies[rcRun] = runs("v0.14.0-rc.1", mergeSHA, "") }, dispatchOptions, waitOut, "approve the release environment"},
		{"published candidate tags the final there", published, resume, finalOut, "is published on"},
		{"dispatch resumes at the final", published, dispatchOptions, finalOut, "is published on"},
		{"candidate as a lightweight tag", func(w *world) {
			published(w)
			w.replies[tagsPath] = []obj{ref("v0.14.0-rc.1", "commit", mergeSHA)}
		}, resume, finalOut, "is published on"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			tt.world(w)
			code, log, output := runTrain(t, w, tt.o)
			if code != 0 || output != tt.want || !strings.Contains(log, tt.log) {
				t.Fatalf("exit %d, log %q, output %q; want exit 0, %q and %q", code, log, output, tt.log, tt.want)
			}
		})
	}
}

// Protection (#775, ADR 0048): a precondition that does not hold, or cannot
// be read, exits 1 and writes no step, so no job that holds the App key
// runs: nothing is opened or tagged.
func TestTrainRefuses(t *testing.T) {
	set := func(path string, v any) func(*world) { return func(w *world) { w.replies[path] = v } }
	after := func(base func(*world), path string, v any) func(*world) {
		return func(w *world) { base(w); w.replies[path] = v }
	}
	issues := func(change func([]obj) []obj) func(*world) { return set(issuesPath, change(goodIssues())) }
	version := func(v string) options { return options{version: v, actor: "Ludocius"} }
	rcTag := ref("v0.14.0-rc.1", "tag", tagObject)
	tests := []struct {
		name  string
		world func(*world)
		o     options
		want  string
	}{
		// The version and who asked for it.
		{"no v", nil, version("0.14.0"), "not a final release tag"},
		{"two numbers", nil, version("v0.14"), "not a final release tag"},
		{"leading zero", nil, version("v0.014.0"), "not a final release tag"},
		{"release candidate", nil, version("v0.14.0-rc.1"), "not a final release tag"},
		{"shell text", nil, version("v0.14.0$(id)"), "not a final release tag"},
		{"second line", nil, version("v0.14.0\nstep=final"), "not a final release tag"},
		{"path", nil, version("v0.14.0/../../x"), "not a final release tag"},
		{"not from main", nil, options{version: testVersion, actor: "Ludocius", ref: "refs/heads/feat/x"}, "from main only"},
		{"no version and no commit", nil, options{}, "either -version or -sha"},
		{"both a version and a commit", nil, options{version: testVersion, actor: "Ludocius", sha: mergeSHA}, "either -version or -sha"},
		{"commit is not one", nil, options{sha: "main"}, "not a commit"},
		{"no actor", nil, options{version: testVersion}, "no login"},
		{"actor is an App", nil, options{version: testVersion, actor: "creep[bot]"}, "no login"},
		{"actor only writes", set(adminPath, obj{"permission": "write"}), dispatchOptions, "not an admin"},
		{"actor cannot be read", set(adminPath, errServer), dispatchOptions, "HTTP 502"},
		// The milestone and the reviews.
		{"open milestone", set(milestonesPath, []obj{{"number": 17, "title": "v0.14", "state": "open"}}), dispatchOptions, "must be closed"},
		{"closed milestone with an open issue", set(milestonesPath, []obj{{"number": 17, "title": "v0.14", "state": "closed", "open_issues": 1}}), dispatchOptions, "1 open issues"},
		{"no milestone", set(milestonesPath, []obj{{"number": 3, "title": "v0.13", "state": "closed"}}), dispatchOptions, "found 0"},
		{"milestones cannot be read", set(milestonesPath, errServer), dispatchOptions, "HTTP 502"},
		{"open pentest issue", issues(func(i []obj) []obj { i[0]["state"] = "open"; return i }), dispatchOptions, "release pentest of v0.14.0, #801, is not closed"},
		{"pentest closed as not planned", issues(func(i []obj) []obj { i[0]["state_reason"] = "not_planned"; return i }), dispatchOptions, "release pentest of v0.14.0, #801"},
		{"open architecture review", issues(func(i []obj) []obj { i[1]["state"] = "open"; return i }), dispatchOptions, "architecture review of v0.14.0, #802"},
		{"no pentest issue", issues(func(i []obj) []obj { return i[1:] }), dispatchOptions, `no issue titled "v0.14.0 release pentest"`},
		{"pentest of another version", issues(func(i []obj) []obj { i[0]["title"] = "v0.14.1 release pentest"; return i }), dispatchOptions, "no issue titled"},
		{"pentest of a version this one ends", issues(func(i []obj) []obj { i[0]["title"] = "v10.14 release pentest, xv0.14 release pentest"; return i }), dispatchOptions, "no issue titled"},
		{"issue about the pentest", issues(func(i []obj) []obj { i[0]["title"] = "chore: postpone the v0.14.0 release pentest"; return i }), dispatchOptions, "no issue titled"},
		{"follow-up of the pentest", issues(func(i []obj) []obj { i[0]["title"] = "chore: v0.14 release pentest findings"; return i }), dispatchOptions, "no issue titled"},
		{"prefix that is not a type", issues(func(i []obj) []obj { i[0]["title"] = "not done: v0.14 release pentest"; return i }), dispatchOptions, "no issue titled"},
		{"outsider's closed look-alike", issues(func(i []obj) []obj { i[0]["author_association"] = "NONE"; return i }), dispatchOptions, "no issue titled"},
		{"a pull request is not the review", issues(func(i []obj) []obj {
			i[0]["pull_request"] = obj{"merged_at": "2026-12-27T00:00:00Z"}
			return i
		}), dispatchOptions, "no issue titled"},
		{"second pentest issue open", issues(func(i []obj) []obj {
			second := reviewIssue(810, "v0.14.0 release pentest")
			second["state"] = "open"
			return append(i, second)
		}), dispatchOptions, "#810"},
		{"patch without its own pentest", set("git/matching-refs/tags/v0.14.1", []obj{}), version("v0.14.1"), `no issue titled "v0.14.1 release pentest"`},
		// main and its CI, before the pull request.
		{"red CI", set(headCI, runs("main", headSHA, "failure")), dispatchOptions, "not green"},
		{"CI red after a green run", set(headCI, runs("main", headSHA, "success", "failure")), dispatchOptions, "not green"},
		{"CI canceled", set(headCI, runs("main", headSHA, "cancelled")), dispatchOptions, "not green"}, //nolint:misspell // the API's spelling
		{"CI running", set(headCI, runs("main", headSHA, "")), dispatchOptions, "running or not green"},
		{"no CI run", set(headCI, runs("main", headSHA)), dispatchOptions, "missing"},
		{"CI of another commit", set(headCI, runs("main", otherSHA, "success")), dispatchOptions, "missing"},
		{"CI of another branch", set(headCI, runs("feat/x", headSHA, "success")), dispatchOptions, "missing"},
		{"CI cannot be read", set(headCI, errServer), dispatchOptions, "HTTP 502"},
		{"main moved", set(mainPath, obj{"object": obj{"type": "commit", "sha": otherSHA}}), dispatchOptions, "main moved"},
		{"no next milestone", set(openMilestones, []obj{{"number": 17, "title": "v0.14", "state": "open"}}), dispatchOptions, "no open milestone after v0.14"},
		// Tags.
		{"final tag exists", set(tagsPath, []obj{ref(testVersion, "tag", tagObject)}), dispatchOptions, "v0.14.0 already exists"},
		{"final tag exists after the candidate", after(published, tagsPath, []obj{rcTag, ref(testVersion, "tag", otherSHA)}), options{sha: mergeSHA}, "v0.14.0 already exists"},
		{"candidate exists without the prep pull request", set(tagsPath, []obj{rcTag}), dispatchOptions, "already tagged"},
		{"tags cannot be read", set(tagsPath, errServer), dispatchOptions, "HTTP 502"},
		// After the merge.
		{"milestone reopened after the merge", after(merged, milestonesPath, []obj{{"number": 17, "title": "v0.14", "state": "open"}}), options{sha: mergeSHA}, "must be closed"},
		{"red CI on the merge", after(merged, mergeCI, runs("main", mergeSHA, "failure")), dispatchOptions, "is not green"},
		{"merged by a writer", func(w *world) {
			merged(w)
			p := prepPR("closed")
			p["merged_by"] = obj{"login": "writer"}
			w.replies[pullPath], w.replies["collaborators/writer/permission"] = p, obj{"permission": "write"}
		}, options{sha: mergeSHA}, "writer merged the release-prep pull request but is not an admin"},
		{"merged by the App itself", func(w *world) {
			merged(w)
			p := prepPR("closed")
			p["merged_by"] = obj{"login": prepAuthor}
			w.replies[pullPath] = p
		}, options{sha: mergeSHA}, "no login of a person"},
		{"merger unknown", func(w *world) {
			merged(w)
			p := prepPR("closed")
			delete(p, "merged_by")
			w.replies[pullPath] = p
		}, options{sha: mergeSHA}, "does not say who merged"},
		{"two prep pull requests", func(w *world) {
			merged(w)
			second := prepPR("open")
			second["number"] = 901
			w.replies[pullsPath] = []obj{prepPR("closed"), second}
		}, dispatchOptions, "two release-prep pull requests"},
		// Between the candidate and the final tag.
		{"second candidate by hand", after(published, tagsPath, []obj{rcTag, ref("v0.14.0-rc.2", "commit", otherSHA)}), options{sha: mergeSHA}, "other than v0.14.0-rc.1"},
		{"candidate on another commit", after(published, tagObjectPath, obj{"object": obj{"type": "commit", "sha": otherSHA}}), options{sha: mergeSHA}, "not on the release-prep merge"},
		{"candidate names no commit", after(published, tagObjectPath, obj{"object": obj{"type": "tree", "sha": mergeSHA}}), options{sha: mergeSHA}, "does not name a commit"},
		{"Release run failed", after(published, rcRun, runs("v0.14.0-rc.1", mergeSHA, "failure")), dispatchOptions, "did not succeed"},
		{"candidate is a draft", after(published, releasePath, obj{"draft": true, "prerelease": true, "immutable": true}), options{sha: mergeSHA}, "not a published, immutable prerelease"},
		{"candidate is not a prerelease", after(published, releasePath, obj{"immutable": true}), options{sha: mergeSHA}, "not a published, immutable prerelease"},
		{"candidate is mutable", after(published, releasePath, obj{"prerelease": true}), options{sha: mergeSHA}, "not a published, immutable prerelease"},
		{"candidate has no release", after(published, releasePath, errNotFound), options{sha: mergeSHA}, "not found"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := newWorld(t)
			if tt.world != nil {
				tt.world(w)
			}
			code, log, output := runTrain(t, w, tt.o)
			if code != 1 || output != "" || !strings.Contains(log, tt.want) {
				t.Fatalf("exit %d, log %q, output %q; want exit 1, %q and no step", code, log, output, tt.want)
			}
			if strings.Count(log, "\n") != 1 || !strings.HasPrefix(log, "::error::releasetrain: ") {
				t.Errorf("the refusal is not one error line: %q", log)
			}
		})
	}
}

// Protection (#775): the runs that start the train on their own name only a
// commit, and it goes on only from the merge of a pull request the App
// opened from its release-prep branch; a look-alike of anyone with write
// access, or a hand-made candidate tag, reaches no tag job.
func TestTrainResumesOnlyItsOwnMerge(t *testing.T) {
	fork := obj{"full_name": "someone/creep"}
	tests := []struct {
		name   string
		change func(obj)
	}{
		{"another author", func(p obj) { p["user"] = obj{"login": "Ludocius"} }},
		{"another App", func(p obj) { p["user"] = obj{"login": "dependabot[bot]"} }},
		{"from a fork", func(p obj) { p["head"].(obj)["repo"] = fork }},
		{"from a deleted fork", func(p obj) { p["head"].(obj)["repo"] = nil }},
		{"another branch", func(p obj) { p["head"].(obj)["ref"] = "packages/creep-v0.14.0" }},
		{"candidate in the branch name", func(p obj) { p["head"].(obj)["ref"] = "release-prep/v0.14.0-rc.1" }},
		{"text in the branch name", func(p obj) { p["head"].(obj)["ref"] = "release-prep/v0.14.0;id" }},
		{"another base", func(p obj) { p["base"] = obj{"ref": "release/v0.14"} }},
		{"not merged", func(p obj) { p["merged_at"] = nil }},
		{"commit is not the merge", func(p obj) { p["merge_commit_sha"] = otherSHA }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := prepPR("closed")
			tt.change(p)
			w := &world{t: t, replies: map[string]any{mergedByCommit: []obj{p}}}
			code, log, output := runTrain(t, w, options{sha: mergeSHA})
			if code != 0 || output != "step=none\nversion=\ntag=\nsha=\n" {
				t.Fatalf("exit %d, log %q, output %q; want the step none", code, log, output)
			}
		})
	}
}

// An open review issue on a later page still stops the release, and a list
// that never ends is an error, not a pass.
func TestListReadsEveryPage(t *testing.T) {
	full := make([]obj, perPage)
	for i := range full {
		full[i] = reviewIssue(i+1, "other")
	}
	w := newWorld(t)
	late := goodIssues()
	late[0]["state"] = "open"
	w.replies[issuesPath] = full
	w.replies["issues?state=all&milestone=17&per_page=100&page=2"] = late
	if code, log, _ := runTrain(t, w, dispatchOptions); code != 1 || !strings.Contains(log, "#801, is not closed") {
		t.Errorf("exit %d, log %q; want a refusal for the issue on page 2", code, log)
	}
	endless := github{get: func(string) ([]byte, error) { return []byte("[" + strings.Repeat("{},", perPage-1) + "{}]"), nil }}
	if _, err := list[issue](endless, "issues"); err == nil {
		t.Error("an endless list passed")
	}
}

func TestLogKeepsOneLine(t *testing.T) {
	w := newWorld(t)
	w.replies[tagsPath] = []obj{ref("v0.14.0-rc.9\n::warning::x\x1b[31m", "commit", otherSHA)}
	merged(w)
	_, log, _ := runTrain(t, w, dispatchOptions)
	if strings.Count(log, "\n") != 1 || strings.Contains(log, "\x1b") {
		t.Errorf("text from GitHub broke the log line: %q", log)
	}
}
