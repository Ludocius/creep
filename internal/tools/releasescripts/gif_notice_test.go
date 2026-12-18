package releasescripts

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

const noticeScript = "../../../website/tapes/notice-check.sh"

// fakeCreep prints FAKE_OUT (printf %b escapes expanded) for "creep version",
// FAKE_ERR on stderr, and exits FAKE_CODE.
const fakeCreep = `#!/bin/sh
[ "$1" = version ] || { echo "fake creep: want version, got $*" >&2; exit 9; }
printf '%b' "${FAKE_OUT:-}"
printf '%b' "${FAKE_ERR:-}" >&2
exit "${FAKE_CODE:-0}"
`

const notTagged = "creep version: notice: creep v0.11.0-3-gabc is not a tagged release and may be behind the latest one: https://github.com/Ludocius/creep/releases\n"

// runSh runs notice-check.sh with sh, as make gifs does (dash on Linux), so
// a bashism fails here. failingGrep puts a grep that exits 2 first on PATH.
func runSh(t *testing.T, failingGrep bool, env map[string]string, args ...string) run {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("make gifs records on Linux images; CI tests its scripts on Linux")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not installed")
	}
	bin := t.TempDir()
	if failingGrep {
		mustWrite(t, filepath.Join(bin, "grep"), "#!/bin/sh\necho 'grep: read error' >&2\nexit 2\n")
		if err := os.Chmod(filepath.Join(bin, "grep"), 0o700); err != nil { //nolint:gosec // G302: the fake must be executable
			t.Fatal(err)
		}
	}
	script, err := filepath.Abs(noticeScript)
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, append([]string{script}, args...)...) //nolint:gosec // G204: the script under test, by fixed name
	cmd.Env = []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH"), "HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir()}
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	r := run{out: string(out)}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		r.code = exit.ExitCode()
	case err != nil:
		t.Fatal(err)
	}
	return r
}

// #736: make gifs runs notice-check.sh with the creep the tapes record
// before any tape; it must stop on any staleness notice (#730), on a creep
// that does not run or prints no version, and on a failed search, read the
// version from stdout alone, and print creep's output without control
// characters.
func TestGifNoticeCheck(t *testing.T) {
	version := "creep v0.12.0\ncommit: abc1234\ngo: go1.27.5\n"
	tests := []struct {
		name           string
		out, err, code string
		noArgs, grep2  bool
		wantCode       int
		want, notWant  string
	}{
		{name: "release build", out: version, want: "creep v0.12.0 prints no staleness notice"},
		{name: "rc build", out: "creep v0.12.0-rc.1\n", want: "creep v0.12.0-rc.1 prints no staleness notice"},
		{name: "docker pull message on stderr first", out: version, err: "Unable to find image 'ghcr.io/charmbracelet/vhs@sha256:7aeb' locally\nStatus: Downloaded newer image\n", want: "creep v0.12.0 prints no staleness notice"},
		{name: "warning that is not the notice", out: version, err: "creep version: warning: x\n", want: "prints no staleness notice"},
		{name: "build past a tag", out: "creep v0.11.0-3-gabc\n", err: notTagged, wantCode: 1, want: "is not a tagged release"},
		{name: "notice names the fix", out: "creep v0.11.0-3-gabc\n", err: notTagged, wantCode: 1, want: "make gifs RELEASE_VERSION=vX.Y.Z"},
		{name: "no build date", out: version, err: "creep version: notice: creep v0.12.0 carries no build date (go install embeds none)\n", wantCode: 1, want: "carries no build date"},
		{name: "old build", out: version, err: "creep version: notice: creep v0.12.0 is 75 days old; newer releases may exist\n", wantCode: 1, want: "75 days old"},
		{name: "notice on stdout", out: version + notTagged, wantCode: 1, want: "would show the staleness notice"},
		{name: "creep fails", out: version, code: "3", wantCode: 1, want: "creep version exited 3"},
		{name: "creep prints nothing", wantCode: 1, want: "printed no version"},
		{name: "first line is not a version", out: "Error: no such image\n", wantCode: 1, want: "printed no version: Error: no such image"},
		{name: "bare creep", out: "creep \n", wantCode: 1, want: "printed no version"},
		{name: "blank version", out: "creep  \n", wantCode: 1, want: "printed no version"},
		{name: "tab version", out: "creep \tv0.12.0\n", wantCode: 1, want: "printed no version"},
		{name: "version only on stderr", err: "creep v0.12.0\n", wantCode: 1, want: "printed no version"},
		{name: "creep fails after a notice", out: version, err: notTagged, code: "2", wantCode: 1, want: "is not a tagged release"},
		{name: "grep fails", out: version, grep2: true, wantCode: 1, want: "cannot search creep's output for the notice"},
		{name: "control characters dropped", out: "creep v0.12.0\n", err: "creep version: notice: \\0033[2K\\0033]0;x\\0007 v0 is not a tagged release\n", wantCode: 1, want: "creep version: notice: [2K]0;x v0 is not", notWant: "\x1b"},
		{name: "no command", noArgs: true, wantCode: 2, want: "usage: notice-check.sh CREEP..."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			creep := filepath.Join(t.TempDir(), "creep")
			mustWrite(t, creep, fakeCreep)
			args := []string{"sh", creep}
			if tt.noArgs {
				args = nil
			}
			env := map[string]string{"FAKE_OUT": tt.out, "FAKE_ERR": tt.err, "FAKE_CODE": tt.code}
			r := runSh(t, tt.grep2, env, args...)
			if r.code != tt.wantCode || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, output %q; want exit %d and %q", r.code, r.out, tt.wantCode, tt.want)
			}
			if tt.notWant != "" && strings.Contains(r.out, tt.notWant) {
				t.Errorf("output %q holds %q", r.out, tt.notWant)
			}
		})
	}
}

// The check is only as good as its match on creep's real notice: build
// creep as make gifs does and run the script on it, so a change to the
// notice's wording or stream fails here, not in a recorded GIF.
func TestGifNoticeCheckRealBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("make gifs records on Linux images; CI tests its scripts on Linux")
	}
	if testing.Short() {
		t.Skip("builds creep")
	}
	now := time.Now().Unix()
	tests := []struct {
		name, version, date string
		code                int
		want                string
	}{
		{name: "release being prepared", version: "v0.12.0", date: strconv.FormatInt(now, 10), want: "creep v0.12.0 prints no staleness notice"},
		{name: "git describe past a tag", version: "v0.11.0-3-gabc1234", date: strconv.FormatInt(now, 10), code: 1, want: "is not a tagged release"},
		{name: "dirty tree", version: "v0.12.0-dirty", date: strconv.FormatInt(now, 10), code: 1, want: "is not a tagged release"},
		{name: "commit over 60 days old", version: "v0.12.0", date: strconv.FormatInt(now-61*24*3600, 10), code: 1, want: "days old"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			bin := filepath.Join(t.TempDir(), "creep")
			ld := "-X github.com/Ludocius/creep/internal/buildinfo.version=" + tt.version +
				" -X github.com/Ludocius/creep/internal/buildinfo.commit=abc1234" +
				" -X github.com/Ludocius/creep/internal/buildinfo.date=" + tt.date
			build := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", ld, "-o", bin, "../../../cmd/creep") //nolint:gosec // G204: fixed package, test-chosen stamps
			if out, err := build.CombinedOutput(); err != nil {
				t.Fatalf("go build: %v\n%s", err, out)
			}
			r := runSh(t, false, nil, bin)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, output %q; want exit %d and %q", r.code, r.out, tt.code, tt.want)
			}
		})
	}
}

// make gifs must stamp the build with RELEASE_VERSION when given and run
// the check, on the binary the tapes mount, before the first tape, so the
// guard cannot be dropped or moved after the recording.
func TestGifsRunNoticeCheck(t *testing.T) {
	mk := readRepo(t, "Makefile")
	start := strings.Index(mk, "\ngifs:\n")
	if start < 0 {
		t.Fatal("Makefile has no gifs target")
	}
	recipe := mk[start:]
	recipe = recipe[:strings.Index(recipe, "\n\n")]
	for _, want := range []string{
		"gifs: export CREEP_VERSION = $(or $(RELEASE_VERSION),$(VERSION))",
		"sh website/tapes/notice-check.sh docker run --rm --network none -v \"$(CURDIR)/website/tapes/.bin:/opt/creep:ro\"",
		"--entrypoint /opt/creep/creep $(VHS_IMAGE)",
	} {
		if !strings.Contains(mk, want) {
			t.Errorf("Makefile lacks %q", want)
		}
	}
	check, tapes := strings.Index(recipe, "notice-check.sh"), strings.Index(recipe, "for t in $(TAPES)")
	if check < 0 || tapes < 0 || check > tapes {
		t.Errorf("the notice check must run before the tapes:\n%s", recipe)
	}
	if _, err := os.Stat(noticeScript); err != nil {
		t.Fatal(err)
	}
}
