package releasescripts

import (
	"encoding/json"
	"strings"
	"testing"
)

const (
	botSlug    = "creep-packages"
	botSignoff = "Signed-off-by: creep-packages[bot] <41898282+creep-packages[bot]@users.noreply.github.com>"
	labelCall  = "api -X POST repos/Ludocius/creep/issues/%s/labels -f labels[]=security-sensitive --silent"
)

type signoffLabelCase struct {
	name     string
	env      map[string]string
	code     int
	want     string
	commit   bool   // whether the one commit and the pull request are written
	labeled  string // the pull request that gets the label; "" none
	anyWrite bool   // whether the branch may be created
}

var signoffLabelCases = []signoffLabelCase{
	{name: "new pull request is signed off and labeled", code: 0, commit: true, labeled: "7", anyWrite: true,
		want: "pull request #7 carries the security-sensitive label"},
	{name: "re-run finds the open pull request and labels it", env: map[string]string{"FAKE_BRANCH_TAKEN": "1", "FAKE_OPEN_PR": "9"},
		labeled: "9", anyWrite: true, want: "an earlier run opened pull request #9"},
	{name: "re-run without an open pull request", env: map[string]string{"FAKE_BRANCH_TAKEN": "1"}, code: 1, anyWrite: true,
		want: "without an open pull request, delete the branch"},
	{name: "found pull request number is not a number", env: map[string]string{"FAKE_BRANCH_TAKEN": "1", "FAKE_OPEN_PR": "9 x"}, code: 1,
		anyWrite: true, want: "is not a number"},
	{name: "label refused", env: map[string]string{"FAKE_LABEL_FAILS": "1"}, code: 1, commit: true, labeled: "7", anyWrite: true,
		want: "cannot add the security-sensitive label to pull request #7"},
	{name: "no slug opens nothing", env: map[string]string{"PACKAGE_APP_SLUG": ""}, code: 1, want: "is not a GitHub App slug"},
	{name: "slug that would break the JSON", env: map[string]string{"PACKAGE_APP_SLUG": `x","body":"y`}, code: 1,
		want: "is not a GitHub App slug"},
	{name: "slug with a newline trailer", env: map[string]string{"PACKAGE_APP_SLUG": "x\nSigned-off-by: y"}, code: 1,
		want: "is not a GitHub App slug"},
	{name: "bot id is not a number", env: map[string]string{"FAKE_BOT_ID": `1"}`}, code: 1, want: "has no numeric id"},
}

// Protection (#452): the App's commit carries a Signed-off-by trailer for
// its bot account in the last paragraph of the message, where the required
// docs-only check reads it, and the pull request it opens, or the open one
// a re-run finds, gets the security-sensitive label. A slug or id that
// could inject JSON or a second trailer stops the run before any write.
func TestPackageReposSignsOffAndLabels(t *testing.T) {
	for _, tt := range signoffLabelCases {
		t.Run(tt.name, func(t *testing.T) {
			dist := t.TempDir()
			writeDist(t, dist, "v0.5.0")
			env := map[string]string{"PACKAGE_REPOS_TOKEN": "t", "PACKAGE_APP_SLUG": botSlug}
			for k, v := range tt.env {
				env[k] = v
			}
			r := runScript(t, env, "v0.5.0", dist)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d with %q:\n%s", r.code, tt.code, tt.want, r.out)
			}
			checkSignoffWrites(t, r, tt)
		})
	}
}

func checkSignoffWrites(t *testing.T, r run, tt signoffLabelCase) {
	t.Helper()
	if !tt.anyWrite && strings.Contains(r.calls, branchCreate) {
		t.Fatalf("created the branch although the sign-off was refused:\n%s", r.calls)
	}
	pull := strings.Index(r.calls, pullCreate)
	if tt.commit != (pull >= 0) || tt.commit != strings.Contains(r.calls, "api graphql ") {
		t.Fatalf("commit and pull request written: %v, want %v:\n%s", pull >= 0, tt.commit, r.calls)
	}
	if tt.commit {
		checkTrailer(t, r.commit)
	}
	label := strings.Index(r.calls, strings.Replace(labelCall, "%s", tt.labeled, 1))
	if tt.labeled == "" {
		if strings.Contains(r.calls, "/labels ") {
			t.Fatalf("labeled a pull request it should not:\n%s", r.calls)
		}
		return
	}
	if label < 0 || label < pull {
		t.Fatalf("pull request #%s not labeled after it was opened:\n%s", tt.labeled, r.calls)
	}
}

// checkTrailer joins the headline and body as GitHub does and requires the
// bot's sign-off alone in the last paragraph, where git and prcheck read
// trailers.
func checkTrailer(t *testing.T, request string) {
	t.Helper()
	var req struct {
		Variables struct {
			Input struct {
				Message struct{ Headline, Body string }
			}
		}
	}
	if err := json.Unmarshal([]byte(request), &req); err != nil {
		t.Fatalf("commit request is not JSON: %v\n%s", err, request)
	}
	msg := req.Variables.Input.Message
	paragraphs := strings.Split(strings.TrimSpace(msg.Headline+"\n\n"+msg.Body), "\n\n")
	if msg.Headline != "chore(packages): creep v0.5.0" || paragraphs[len(paragraphs)-1] != botSignoff {
		t.Fatalf("commit message %q / %q lacks the trailer %q", msg.Headline, msg.Body, botSignoff)
	}
}
