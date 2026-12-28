package main

import (
	"regexp"
	"strings"
	"testing"
)

var (
	usesLine   = regexp.MustCompile(`(?m)^\s*-?\s*uses:\s*(\S+)`)
	pinnedUses = regexp.MustCompile(`^[\w.-]+/[\w./-]+@[0-9a-f]{40}$`)
	imageLine  = regexp.MustCompile(`(?m)^\s*image:\s*(\S+)`)
	pinnedImg  = regexp.MustCompile(`@sha256:[0-9a-f]{64}$`)
)

// Protection (#356, ADR 0038, threat model B8): the live-record workflow
// records fixtures from the runner's own pinned model and only uploads them
// for review. It holds no secret, pushes nothing, runs with a read-only
// token, never on pull_request_target or a fork's pull request (v0.6
// release pentest), and pins every action and image.
func TestLiveRecordWorkflowIsReadOnly(t *testing.T) {
	wf := readRepo(t, ".github", "workflows", "live-record.yml")
	tests := []struct {
		name, needle string
		want         bool
	}{
		{"no permissions at the top", "\npermissions: {}\n", true},
		{"read-only job token", "    permissions:\n      contents: read\n", true},
		{"dispatch trigger", "\n  workflow_dispatch:\n", true},
		{"pull requests that touch it", "\n  pull_request:\n    paths:\n      - .github/workflows/live-record.yml\n", true},
		{"no pull_request_target", "pull_request_target:", false},
		{"no fork pull request", "    if: github.event_name != 'pull_request' || github.event.pull_request.head.repo.full_name == github.repository\n", true},
		{"no schedule", "schedule:", false},
		{"no push trigger", "\n  push:", false},
		{"no secret", "secrets.", false},
		{"no environment", "environment:", false},
		{"no write permission", ": write", false},
		{"no git push", "git push", false},
		{"no git commit", "git commit", false},
		{"no persisted checkout token", "persist-credentials: false", true},
		{"loopback endpoint only", "CREEP_LIVE_ENDPOINT: http://127.0.0.1:11434/v1\n", true},
		{"no raw bench fixture uploaded", "path: ${{ runner.temp }}/live-recordings/\n", true},
		{"no raw bench output uploaded", "path: ${{ runner.temp }}/live-bench/\n", true},
	}
	for _, tt := range tests {
		if got := strings.Contains(wf, tt.needle); got != tt.want {
			t.Errorf("%s: contains %q = %t, want %t", tt.name, tt.needle, got, tt.want)
		}
	}
	if n := strings.Count(wf, "permissions:"); n != 2 {
		t.Errorf("live-record.yml sets permissions %d times, want the top level and the one job", n)
	}
	checkPinned(t, wf)
}

// The reader, discovery and calibration recordings are replayed offline and
// uploaded before the bench starts, so a bench that fails or runs out of
// budget cannot lose them, and nothing is uploaded unreplayed (#782).
func TestLiveRecordUploadsBeforeTheBench(t *testing.T) {
	wf := readRepo(t, ".github", "workflows", "live-record.yml")
	last := -1
	for _, step := range []string{
		"-run '^TestAppsReplay$' ./internal/reader -update",
		"-run '^TestLiveSmallModelReplay$' ./internal/discover -update",
		"-run '^TestLiveCalibrationReplay$' ./internal/calibrate -update",
		"go test -count=1 ./internal/reader ./internal/discover ./internal/calibrate\n",
		"name: live-recordings\n",
		"./creep bench --record",
		"go test -count=1 ./internal/bench\n",
		"name: live-bench\n",
	} {
		at := strings.Index(wf, step)
		if at <= last || strings.Count(wf, step) != 1 {
			t.Fatalf("live-record.yml must hold %q once, after the step before it", step)
		}
		last = at
	}
}

func checkPinned(t *testing.T, wf string) {
	t.Helper()
	uses := usesLine.FindAllStringSubmatch(wf, -1)
	if len(uses) == 0 {
		t.Fatal("live-record.yml uses no action")
	}
	for _, m := range uses {
		if !pinnedUses.MatchString(m[1]) {
			t.Errorf("action %q is not pinned by commit SHA", m[1])
		}
	}
	images := imageLine.FindAllStringSubmatch(wf, -1)
	if len(images) == 0 {
		t.Fatal("live-record.yml runs no service image")
	}
	for _, m := range images {
		if !pinnedImg.MatchString(m[1]) {
			t.Errorf("image %q is not pinned by digest", m[1])
		}
	}
}

// The recordings run the cheap pinned model of the Ollama e2e path check,
// not the nightly bench's 7B (#355, ADR 0038 amendment): a re-pin of one
// is a re-pin of the other, and the recordings' names and headers carry
// that digest.
func TestLiveRecordPinsTheE2EModel(t *testing.T) {
	live := readRepo(t, ".github", "workflows", "live-record.yml")
	e2e := readRepo(t, ".github", "workflows", "ollama-e2e.yml")
	l, e := digestLine.FindStringSubmatch(live), digestLine.FindStringSubmatch(e2e)
	if l == nil || e == nil || l[1] != e[1] {
		t.Fatalf("BASE_MODEL_DIGEST: live-record.yml %v, ollama-e2e.yml %v", l, e)
	}
	model := modelLine.FindStringSubmatch(live)
	if model == nil || !strings.HasSuffix(model[1], "-"+l[1][:12]) {
		t.Errorf("live-record.yml BENCH_MODEL %v must end with the digest prefix", model)
	}
	if !strings.Contains(live, "CREEP_LIVE_BASE_DIGEST: "+l[1]+"\n") {
		t.Error("the recordings' header digest is not the pinned digest")
	}
}
