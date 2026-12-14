package ciscripts

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeDocker plays the registry. It logs its arguments to $FAKE_LOG, fails
// its first $FAKE_FAILS calls with $FAKE_ERR on stderr and exit $FAKE_CODE
// (1 by default), fails every lookup by digest with $FAKE_PINNED_ERR when
// set, and otherwise prints $FAKE_PINNED for a lookup by digest and
// $FAKE_ANSWER for the tag.
const fakeDocker = `#!/bin/bash
printf '%s\n' "$@" >> "$FAKE_LOG"
count="$FAKE_LOG.count"
n=$(( $(cat "$count" 2>/dev/null || echo 0) + 1 ))
echo "$n" > "$count"
if [ "$n" -le "${FAKE_FAILS:-0}" ]; then
  printf '%s\n' "$FAKE_ERR" >&2
  exit "${FAKE_CODE:-1}"
fi
case "${!#}" in
  golang@*)
    [ -z "$FAKE_PINNED_ERR" ] || { printf '%s\n' "$FAKE_PINNED_ERR" >&2; exit 1; }
    printf '%s\n' "$FAKE_PINNED" ;;
  *) printf '%s\n' "$FAKE_ANSWER" ;;
esac
`

// fakeSleep records each backoff instead of waiting.
const fakeSleep = "#!/bin/bash\necho \"$1\" >> \"$FAKE_SLEEPS\"\n"

// digestRun is what one tester-digest.sh run left behind: its exit and
// output, the docker calls, the backoffs and what it wrote to GITHUB_OUTPUT.
type digestRun struct {
	result
	calls, sleeps, status string
}

func runTesterDigest(t *testing.T, gomod, tester string, env map[string]string) digestRun {
	t.Helper()
	repo := t.TempDir()
	writeRepoFile(t, repo, "go.mod", gomod)
	writeRepoFile(t, repo, ".claude/agents/tester.md", tester)
	bin := fakes(t, map[string]string{"docker": fakeDocker, "sleep": fakeSleep})
	logs := t.TempDir()
	all := map[string]string{
		"FAKE_LOG":      filepath.Join(logs, "docker.log"),
		"FAKE_SLEEPS":   filepath.Join(logs, "sleeps.log"),
		"GITHUB_OUTPUT": filepath.Join(logs, "output"),
	}
	for k, v := range env {
		all[k] = v
	}
	r := runBash(t, testerDigestScript, repo, bin, all)
	return digestRun{r, readIfExists(t, all["FAKE_LOG"]), readIfExists(t, all["FAKE_SLEEPS"]), readIfExists(t, all["GITHUB_OUTPUT"])}
}

// Protection (#598): only a Go version mismatch fails. When the tag moved,
// the pinned digest is looked up in library/golang: an index whose Linux
// images all carry version <go.mod toolchain>[-variant] is a republish of the
// same Go and passes with a warning and status=republished; another Go, a
// near version, no version, a platform manifest, a malformed answer or a
// digest the registry does not hold fails. A rate limit, 5xx, reset, DNS or
// connect timeout, or call timeout is retried twice with backoff, and when the
// tag lookup still gets no answer the run passes with status=unavailable,
// while a moved tag whose pin lookup gets none fails (#598 T1); not
// found, unauthorized or an unknown host (no such host) fail at once. A
// failed run records no status.
func TestTesterDigestRepublish(t *testing.T) {
	const (
		digest  = "sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb"
		moved   = "sha256:" + "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
		index   = "application/vnd.oci.image.index.v1+json"
		gomod   = "module x\n\ntoolchain go1.27.5\n"
		tester  = "`docker run --rm --network none golang:1.27.5@" + digest + " go test ./...`\n"
		tagCall = "buildx\nimagetools\ninspect\n--format\n{{.Manifest.MediaType}} {{.Manifest.Digest}}\ngolang:1.27.5\n"
		pinCall = "buildx\nimagetools\ninspect\n--format\n" +
			`{{.Manifest.MediaType}}{{range .Manifest.Manifests}} {{index .Annotations "org.opencontainers.image.version"}}{{end}}` +
			"\ngolang@" + digest + "\n"
		trixie    = index + " 1.27.5-trixie  1.27.5-trixie  1.27.5-alpine3.22  "
		rateLimit = "toomanyrequests: You have reached your pull rate limit"
		warn      = "::warning title=tester-digest::"
	)
	ok, current := index+" "+digest, index+" "+moved
	cases := []struct {
		name, answer, pinned, pinnedErr string
		fails                           int
		err, code                       string
		wantCode                        int
		wantCalls, wantSleeps           string
		wantStatus, wantOut             string
	}{
		{"republished", current, trixie, "", 0, "", "", 0, tagCall + pinCall, "", "republished", warn + "golang:1.27.5 was republished"},
		{"republished, docker list, bare version", current, "application/vnd.docker.distribution.manifest.list.v2+json 1.27.5", "", 0, "", "", 0, tagCall + pinCall, "", "republished", "still Go 1.27.5"},
		{"pin left at the old Go", current, index + " 1.27.4-trixie 1.27.4-trixie", "", 0, "", "", 1, tagCall + pinCall, "", "", "is not a golang:1.27.5 image"},
		{"one image of another Go", current, trixie + "1.27.4-trixie", "", 0, "", "", 1, tagCall + pinCall, "", "", "is not a golang:1.27.5 image"},
		{"near version", current, index + " 1.27.50-trixie", "", 0, "", "", 1, tagCall + pinCall, "", "", "is not a golang:1.27.5 image"},
		{"empty variant", current, index + " 1.27.5-", "", 0, "", "", 1, tagCall + pinCall, "", "", "is not a golang:1.27.5 image"},
		{"variant with markup", current, index + " 1.27.5-trixie::error::x", "", 0, "", "", 1, tagCall + pinCall, "", "", "is not a golang:1.27.5 image"},
		{"no version annotation", current, index + "   ", "", 0, "", "", 1, tagCall + pinCall, "", "", "names no Go version"},
		{"pin is a platform manifest", current, "application/vnd.oci.image.manifest.v1+json 1.27.5", "", 0, "", "", 1, tagCall + pinCall, "", "", "not a multi-arch index"},
		{"two answers for the pin", current, trixie + "\n" + trixie, "", 0, "", "", 1, tagCall + pinCall, "", "", "resolved to 2 non-empty lines"},
		{"empty answer for the pin", current, "", "", 0, "", "", 1, tagCall + pinCall, "", "", "resolved to 0 non-empty lines"},
		{"pin not in library/golang", current, "", "golang@" + digest + ": not found", 0, "", "", 1, tagCall + pinCall, "", "", "cannot resolve golang@" + digest},
		{"rate limited twice, then answers", ok, "", "", 2, rateLimit, "", 0, strings.Repeat(tagCall, 3), "15\n45\n", "ok", "is the tag's index digest"},
		{"rate limited throughout", ok, "", "", 9, rateLimit, "", 0, strings.Repeat(tagCall, 3), "15\n45\n", "unavailable", warn + "Docker Hub did not answer for golang:1.27.5 after 3 attempts"},
		{"429 status line", ok, "", "", 9, "unexpected status from HEAD request: 429 Too Many Requests", "", 0, strings.Repeat(tagCall, 3), "15\n45\n", "unavailable", "after 3 attempts"},
		{"503 throughout", ok, "", "", 9, "unexpected status from HEAD request to https://registry-1.docker.io/v2/library/golang/manifests/1.27.5: 503 Service Unavailable", "", 0, strings.Repeat(tagCall, 3), "15\n45\n", "unavailable", "after 3 attempts"},
		{"timed out throughout", ok, "", "", 9, "", "124", 0, strings.Repeat(tagCall, 3), "15\n45\n", "unavailable", "after 3 attempts"},
		{"connection reset once", ok, "", "", 1, "read tcp: connection reset by peer", "", 0, tagCall + tagCall, "15\n", "ok", "is the tag's index digest"},
		{"moved tag, pin rate limited", current, "", rateLimit, 0, "", "", 1, tagCall + strings.Repeat(pinCall, 3), "15\n45\n", "", "golang:1.27.5 moved to " + moved + ", and Docker Hub did not answer for the pinned " + digest + " after 3 attempts, so the pin could not be verified"},
		{"dns lookup timeout throughout", ok, "", "", 9, "dial tcp: lookup registry-1.docker.io on 127.0.0.53:53: read udp 127.0.0.1:41000->127.0.0.53:53: i/o timeout", "", 0, strings.Repeat(tagCall, 3), "15\n45\n", "unavailable", "after 3 attempts"},
		{"connect timeout throughout", ok, "", "", 9, "dial tcp 44.208.254.194:443: i/o timeout", "", 0, strings.Repeat(tagCall, 3), "15\n45\n", "unavailable", "after 3 attempts"},
		{"unknown host", ok, "", "", 9, "dial tcp: lookup registry-1.docker.io: no such host", "", 1, tagCall, "", "", "cannot resolve golang:1.27.5"},
		{"tag not found", ok, "", "", 9, "golang:1.27.5: not found", "", 1, tagCall, "", "", "cannot resolve golang:1.27.5"},
		{"unauthorized", ok, "", "", 9, "unexpected status: 401 Unauthorized", "", 1, tagCall, "", "", "cannot resolve golang:1.27.5"},
		{"5xx-like number in a not found", ok, "", "", 9, "golang:1.27.500: not found", "", 1, tagCall, "", "", "cannot resolve golang:1.27.5"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"FAKE_ANSWER": tc.answer, "FAKE_PINNED": tc.pinned, "FAKE_PINNED_ERR": tc.pinnedErr, "FAKE_ERR": tc.err, "FAKE_CODE": tc.code}
			if tc.fails > 0 {
				env["FAKE_FAILS"] = strconv.Itoa(tc.fails)
			}
			r := runTesterDigest(t, gomod, tester, env)
			if r.code != tc.wantCode || !strings.Contains(r.out, tc.wantOut) {
				t.Fatalf("exit %d, want %d with %q; output:\n%s", r.code, tc.wantCode, tc.wantOut, r.out)
			}
			if r.calls != tc.wantCalls {
				t.Fatalf("docker calls:\n%s\nwant:\n%s", r.calls, tc.wantCalls)
			}
			wantStatus := ""
			if tc.wantStatus != "" {
				wantStatus = "status=" + tc.wantStatus + "\n"
			}
			if r.status != wantStatus || r.sleeps != tc.wantSleeps {
				t.Fatalf("status %q, want %q; sleeps %q, want %q", r.status, wantStatus, r.sleeps, tc.wantSleeps)
			}
		})
	}
}
