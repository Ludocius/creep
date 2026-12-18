package main

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

const verifyStep = `go run ./internal/tools/releaseverify -tag "$GITHUB_REF_NAME" -bundle dist/checksums.txt.sigstore.json dist/checksums.txt`

// TestReleaseRunsReleaseVerify keeps the check wired (auditor A1): the
// release job verifies like creep update before the draft is published,
// and package-verify again on the published files, before package-repos
// can read the App key.
func TestReleaseRunsReleaseVerify(t *testing.T) {
	data, err := os.ReadFile("../../../.github/workflows/release.yml")
	if err != nil {
		t.Fatal(err)
	}
	wf := strings.ReplaceAll(string(data), "\r\n", "\n")
	release, verify := job(t, wf, "release"), job(t, wf, "package-verify")
	publish := strings.Index(release, "- name: Publish the release")
	tests := []struct {
		name string
		ok   bool
	}{
		{"release job verifies", strings.Contains(release, verifyStep)},
		{"before the draft is published", publish > 0 && strings.Index(release, verifyStep) < publish},
		{"package-verify verifies the published files", strings.Contains(verify, "gh release download") && strings.Index(verify, "gh release download") < strings.Index(verify, verifyStep)},
		{"package-verify checks out without credentials", strings.Contains(verify, "persist-credentials: false")},
	}
	for _, tt := range tests {
		if !tt.ok {
			t.Errorf("release.yml: %s: false", tt.name)
		}
	}
}

// nextJob is the line of the next top-level job.
var nextJob = regexp.MustCompile(`\n  [a-z][a-z0-9-]*:\n`)

// job returns the body of the top-level job name in workflow wf.
func job(t *testing.T, wf, name string) string {
	t.Helper()
	head := "\n  " + name + ":\n"
	start := strings.Index(wf, head)
	if start < 0 {
		t.Fatalf("release.yml: no %s job", name)
	}
	body := wf[start+len(head):]
	if loc := nextJob.FindStringIndex(body); loc != nil {
		return body[:loc[0]]
	}
	return body
}
