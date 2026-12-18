package selfupdate

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/gateway/sigstore"
	"github.com/Ludocius/creep/internal/gateway/sigstore/sigstoretest"
)

// TestChecksums is the name rule creep update and the release workflow
// share (pentester P4, #745): every line a digest and a name of this
// version's assets, no name twice, at least one name.
func TestChecksums(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	tests := []struct {
		name  string
		tag   string
		sums  string
		names int
		err   string // "" accepts
	}{
		{name: "archives and SBOMs of the version", tag: "v1.2.0", sums: sum + "  creep_1.2.0_linux_amd64.tar.gz\n" + sum + "  creep_1.2.0_linux_amd64.tar.gz.sbom.json\n", names: 2},
		{name: "release candidate", tag: "v1.2.0-rc.1", sums: sum + "  creep_1.2.0-rc.1_windows_arm64.zip\n", names: 1},
		{name: "an extra artifact named otherwise", tag: "v1.2.0", sums: sum + "  creep_1.2.0_linux_amd64.tar.gz\n" + sum + "  install.sh\n", err: "not an asset of v1.2.0"},
		{name: "another version's asset", tag: "v1.2.0", sums: sum + "  creep_1.1.0_linux_amd64.tar.gz\n", err: "not an asset of"},
		{name: "a final tag's names under a candidate", tag: "v1.2.0-rc.1", sums: sum + "  creep_1.2.0_linux_amd64.tar.gz\n", err: "not an asset of"},
		{name: "a version that only shares a prefix", tag: "v1.2.0", sums: sum + "  creep_1.2.00_linux_amd64.tar.gz\n", err: "not an asset of"},
		{name: "a name twice", tag: "v1.2.0", sums: sum + "  creep_1.2.0_linux_amd64.tar.gz\n" + sum + "  creep_1.2.0_linux_amd64.tar.gz\n", err: "twice"},
		{name: "a short digest", tag: "v1.2.0", sums: "abcd  creep_1.2.0_linux_amd64.tar.gz\n", err: "malformed"},
		{name: "no separator", tag: "v1.2.0", sums: sum + " creep_1.2.0_linux_amd64.tar.gz\n", err: "malformed"},
		{name: "a blank line", tag: "v1.2.0", sums: sum + "  creep_1.2.0_linux_amd64.tar.gz\n\n", err: "malformed"},
		{name: "a control character in a name", tag: "v1.2.0", sums: sum + "  \x1b[2Jevil\n", err: "not an asset of"},
		{name: "empty", tag: "v1.2.0", sums: "", err: "lists no asset"},
		{name: "a line over the scanner's limit", tag: "v1.2.0", sums: sum + "  creep_1.2.0_" + strings.Repeat("a", 70<<10) + "\n", err: "checksums.txt:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Checksums([]byte(tt.sums), tt.tag)
			if tt.err == "" {
				if err != nil || len(got) != tt.names {
					t.Fatalf("Checksums = %d names, %v; want %d", len(got), err, tt.names)
				}
				return
			}
			if !errors.Is(err, ErrRelease) || !strings.Contains(err.Error(), tt.err) {
				t.Fatalf("Checksums = %v, want ErrRelease with %q", err, tt.err)
			}
			if strings.ContainsRune(err.Error(), 0x1b) {
				t.Fatalf("error %q carries a control character", err)
			}
		})
	}
}

// TestRunBoundsTheLatestRequest holds the latest-release request to
// Options.CheckTimeout, which update.mode auto sets as notify does, and
// leaves the download after a newer tag to the caller's bound (pentester
// P1, #745). A fake GitHub that never answers ends the update with the
// check's deadline, before any download and with nothing replaced.
func TestRunBoundsTheLatestRequest(t *testing.T) {
	f := sigstoretest.New(t)
	root, err := sigstore.ParseTrustedRoot(f.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name          string
		timeout       time.Duration
		stall         bool // the latest-release request never answers
		latestBounded bool
		want          error // nil: replaced
	}{
		{name: "creep update: only the caller's bound", timeout: 0},
		{name: "auto: the latest request bounded, the download not", timeout: time.Hour, latestBounded: true},
		{name: "auto against a stalling GitHub", timeout: time.Millisecond, stall: true, latestBounded: true, want: context.DeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newFake(t, f, release{tag: "v1.2.0", goos: "linux"})
			deps := fake.deps(root, nil)
			bounded := map[string]bool{}
			deps.Fetch = func(ctx context.Context, url string, max int64) ([]byte, error) {
				_, has := ctx.Deadline()
				bounded[url] = has
				if tt.stall && url == latestURL {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return fake.fetch(ctx, url, max)
			}
			exe := installedAt(t, "linux")
			res, err := Run(context.Background(), deps, Options{
				Current: "v1.1.0", Exe: exe, GOOS: "linux", GOARCH: "amd64", CheckTimeout: tt.timeout,
				Getenv: func(string) string { return "" },
			})
			checkOutcome(t, exe, res, err, tt.want, false)
			if bounded[latestURL] != tt.latestBounded {
				t.Fatalf("latest request bounded = %v, want %v", bounded[latestURL], tt.latestBounded)
			}
			for _, url := range fake.fetched {
				if url != latestURL && bounded[url] {
					t.Fatalf("download %s got the check's deadline", url)
				}
			}
			if tt.stall && len(fake.fetched) != 0 {
				t.Fatalf("downloads after a stalled check: %v", fake.fetched)
			}
		})
	}
}
