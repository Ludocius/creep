package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/report"
)

// lockDir removes every permission on dir (or a file) until the test ends.
// Windows has no chmod for directories and root reads anything, so both
// skip.
func lockDir(t *testing.T, dir string) {
	t.Helper()
	skipUnlessLockable(t)
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // G302: restores the test's own temporary directory so it can be removed
}

func skipUnlessLockable(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a Unix user that a chmod 000 directory stops")
	}
}

// unreadable decides each walk error alone (#463): only a directory below
// the root that the operating system refuses is listed and skipped; the
// root, a file and any other error still stop the walk.
func TestWalkUnreadableDecision(t *testing.T) {
	denied := &fs.PathError{Op: "openat", Path: "x", Err: fs.ErrPermission}
	errIO := &fs.PathError{Op: "readdirent", Path: "disk", Err: errors.New("input/output error")}
	tests := []struct {
		name    string
		rel     string
		dir     bool
		nilDir  bool
		err     error
		wantErr error
		wantGap bool
	}{
		{"denied directory", "AppData/Local/ElevatedDiagnostics", true, false, denied, fs.SkipDir, true},
		{"denied directory, wrapped", "secret", true, false, fmt.Errorf("read: %w", denied), fs.SkipDir, true},
		{"denied root", ".", true, false, denied, denied, false},
		{"denied root, no entry", ".", false, true, denied, denied, false},
		{"denied file entry", "a.py", false, false, denied, denied, false},
		{"missing directory", "gone", true, false, fs.ErrNotExist, fs.ErrNotExist, false},
		{"i/o error", "disk", true, false, errIO, errIO, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := repoWalk{tree: newWalkedTree()}
			var d fs.DirEntry = deniedEntry{dir: tt.dir}
			if tt.nilDir {
				d = nil
			}
			err := w.unreadable(tt.rel, d, tt.err)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("error %v, want %v", err, tt.wantErr)
			}
			want := []report.NotEvaluated{}
			if tt.wantGap {
				want = append(want, report.NotEvaluated{Path: tt.rel, Reason: report.SkipReadFailed})
			}
			if !slices.Equal(append([]report.NotEvaluated{}, w.files.gaps...), want) {
				t.Fatalf("gaps %+v, want %+v", w.files.gaps, want)
			}
		})
	}
}

type deniedEntry struct{ dir bool }

func (e deniedEntry) Name() string               { return "x" }
func (e deniedEntry) IsDir() bool                { return e.dir }
func (e deniedEntry) Info() (fs.FileInfo, error) { return nil, fs.ErrInvalid }
func (e deniedEntry) Type() fs.FileMode {
	if e.dir {
		return fs.ModeDir
	}
	return 0
}

// A real unreadable directory is listed read_failed and its siblings are
// still walked; an unreadable root fails with context.
func TestWalkUnreadableDirectory(t *testing.T) {
	tests := []struct {
		name      string
		lock      string
		wantPaths []string
		wantErr   string
	}{
		{"top-level directory", "secret", []string{"main.py", "z/after.py", "z/deep/hidden.py"}, ""},
		{"nested directory", "z/deep", []string{"main.py", "secret/app.py", "z/after.py"}, ""},
		{"repository root", ".", nil, "walk repository: "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range []string{"main.py", "secret/app.py", "z/after.py", "z/deep/hidden.py"} {
				writeTestFile(t, filepath.Join(dir, filepath.FromSlash(name)))
			}
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()
			lockDir(t, filepath.Join(dir, filepath.FromSlash(tt.lock)))
			got, err := walkRepo(context.Background(), root)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error %v, want %q", err, tt.wantErr)
				}
				return
			}
			want := []report.NotEvaluated{{Path: tt.lock, Reason: report.SkipReadFailed}}
			if err != nil || !slices.Equal(got.paths, tt.wantPaths) || !slices.Equal(got.gaps, want) {
				t.Fatalf("paths %v gaps %+v err %v, want %v and %+v", got.paths, got.gaps, err, tt.wantPaths, want)
			}
		})
	}
}

func writeTestFile(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x = 1\n"), 0o600); err != nil { //nolint:gosec // G703: names from the test table
		t.Fatal(err)
	}
}

// A scan over an unreadable directory finishes, exits 4 (ADR 0007) and
// names the directory escaped; its name never reaches a model request,
// and the hint says the directory is not a repository root.
func TestScanUnreadableDirectory(t *testing.T) {
	tests := []struct {
		name string
		dir  string
		want string
	}{
		{"plain name", "lockedq7x", "lockedq7x  read_failed"},
		{"name with terminal escapes", "x\x1b[2Jhiddenq7x", `x\x1b[2Jhiddenq7x  read_failed`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			skipUnlessLockable(t)
			cfg := scanRepo(t, map[string]string{"main.py": helloRoute, tt.dir + "/app.py": flaskRoute}, "")
			lockDir(t, tt.dir)
			deps, leaked := watchName(fakeDeps(&fakeModel{}, calibrate.TierM), tt.dir)
			code, out, errOut := runScanWith(deps, "scan", "--config", cfg)
			heading := "files not evaluated in full: 1 (a read_failed path may be a whole directory the walk could not read)"
			if code != exitcode.Incomplete || !strings.Contains(out, tt.want) || !strings.Contains(out, heading) || strings.Contains(out, "\x1b") {
				t.Fatalf("exit %d, want %d and %q\n%s\n%s", code, exitcode.Incomplete, tt.want, out, errOut)
			}
			if !strings.Contains(errOut, "creep scan: no .git in the current directory") {
				t.Errorf("no repository-root hint:\n%s", errOut)
			}
			if *leaked {
				t.Fatal("a model request carried the unreadable directory's name")
			}
			checkJSONReport(t, string(report.SkipReadFailed))
		})
	}
}

// watchName wraps deps so that leaked turns true when a request carries
// name.
func watchName(deps scanDeps, name string) (scanDeps, *bool) {
	leaked := new(bool)
	connect := deps.connect
	deps.connect = func(cfg *config.Resolved, dir string, w io.Writer) (modelLink, error) {
		link, err := connect(cfg, dir, w)
		send := link.send
		link.send = func(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
			*leaked = *leaked || bytes.Contains(c.Payload, []byte(name))
			return send(ctx, c)
		}
		return link, err
	}
	return deps, leaked
}

// The estimate counts unreadable paths, directories the walk skips and
// files discovery cannot read alike, prints no path (printEstimate) and
// exits 4 as the scan would (tester T1): its figures are a lower bound. A
// repository with .git gets no hint.
func TestEstimateUnreadablePath(t *testing.T) {
	tests := []struct {
		name     string
		lock     string // path made unreadable, or ""
		git      bool
		wantCode int
		wantHint bool
	}{
		{"unreadable directory, no .git", "lockedq7x", false, exitcode.Incomplete, true},
		{"unreadable directory in a repository", "lockedq7x", true, exitcode.Incomplete, false},
		{"unreadable file in a repository", "lockedq7x/app.py", true, exitcode.Incomplete, false},
		{"readable repository", "", true, exitcode.OK, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"app.py": "@flask", "lockedq7x/app.py": flaskRoute}, "")
			if tt.git {
				if err := os.Mkdir(".git", 0o700); err != nil {
					t.Fatal(err)
				}
			}
			if tt.lock != "" {
				lockDir(t, filepath.FromSlash(tt.lock))
			}
			code, out, errOut := runScanWith(offlineDeps(t, true), "estimate", "--config", cfg)
			partial := strings.Contains(out, "PARTIAL ESTIMATE: 1 paths could not be read")
			if code != tt.wantCode || partial != (tt.lock != "") || strings.Contains(out, "lockedq7x") {
				t.Fatalf("exit %d, want %d (partial %v)\nstdout:\n%s\nstderr:\n%s", code, tt.wantCode, tt.lock != "", out, errOut)
			}
			if strings.Contains(errOut, "no .git") != tt.wantHint {
				t.Errorf("hint %v, want %v:\n%s", !tt.wantHint, tt.wantHint, errOut)
			}
		})
	}
}
