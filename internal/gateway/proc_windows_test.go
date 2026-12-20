package gateway

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestTaskkillPath (#226): taskkill runs only from System32 under a
// drive-letter Windows directory, never from the current directory, a
// drive-relative path or a network share.
func TestTaskkillPath(t *testing.T) {
	tests := []struct {
		root, want string
	}{
		{`C:\Windows`, `C:\Windows\System32\taskkill.exe`},
		{`D:\WinNT\`, `D:\WinNT\System32\taskkill.exe`},
		{"", ""},
		{"Windows", ""},
		{`C:Windows`, ""},
		{`\\attacker\share`, ""},
		{`\\?\C:\Windows`, ""},
		{`\\.\C:\Windows`, ""},
	}
	for _, tt := range tests {
		got, ok := taskkillPath(tt.root)
		if got != tt.want || ok != (tt.want != "") {
			t.Errorf("taskkillPath(%q) = %q, %v; want %q", tt.root, got, ok, tt.want)
		}
	}
}

// TestTaskkillCmd (#477): the tree kill runs bin with fixed arguments from
// bin's directory, with SystemDrive from bin's own drive as its whole
// environment: none of the operator's, and never an empty one, which made
// taskkill too slow to beat its timeout.
func TestTaskkillCmd(t *testing.T) {
	t.Setenv("SystemDrive", `\attacker\share`)
	tests := []struct {
		bin, dir string
		env      []string
	}{
		{`C:\Windows\System32\taskkill.exe`, `C:\Windows\System32`, []string{"SystemDrive=C:"}},
		{`D:\WinNT\System32\taskkill.exe`, `D:\WinNT\System32`, []string{"SystemDrive=D:"}},
	}
	for _, tt := range tests {
		kill := taskkillCmd(t.Context(), tt.bin, 42)
		if want := []string{tt.bin, "/T", "/F", "/PID", "42"}; !slices.Equal(kill.Args, want) {
			t.Errorf("taskkillCmd(%q).Args = %q, want %q", tt.bin, kill.Args, want)
		}
		if kill.Dir != tt.dir {
			t.Errorf("taskkillCmd(%q).Dir = %q, want %q", tt.bin, kill.Dir, tt.dir)
		}
		if !slices.Equal(kill.Env, tt.env) {
			t.Errorf("taskkillCmd(%q).Env = %q, want %q", tt.bin, kill.Env, tt.env)
		}
	}
}

// TestTaskkillTreeIsQuick (#477): with no SystemDrive taskkill took 4 to 12
// seconds, often past taskkillTimeout, so the tree outlived the run. The
// kill must end the process well inside the timeout.
func TestTaskkillTreeIsQuick(t *testing.T) {
	ping := filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE")
	victim := exec.Command(ping, "-n", "60", "127.0.0.1")
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = victim.Wait(); close(done) }()
	t.Cleanup(func() { _ = victim.Process.Kill() })
	start := time.Now()
	taskkillTree(victim.Process.Pid)
	if took := time.Since(start); took > taskkillTimeout/2 {
		t.Errorf("taskkill took %s, want under %s", took, taskkillTimeout/2)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the process outlived taskkill")
	}
}

// TestRunGroupKillsTreeWithoutTaskkill (#756): on a loaded host taskkill
// passed its own bound and the CLI's helper outlived the timeout. With a
// Windows directory taskkill may not run from, the job object alone must
// still kill the helper.
func TestRunGroupKillsTreeWithoutTaskkill(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	mark := filepath.Join(t.TempDir(), "late-mark")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	cmd := exec.CommandContext(ctx, self)
	cmd.Env = append(os.Environ(), fakeCLIEnv+"=spawnhang", fakeMarkEnv+"="+mark)
	cmd.WaitDelay = waitDelay
	// The fake CLI starts its helper only at the end of its input, long
	// after runGroup, which joins the CLI to its job right after the start.
	cmd.Stdin = &lateEOF{wait: time.Second}
	t.Setenv("SystemRoot", "relative")
	go cancelOnceMarked(ctx, mark, cancel)
	if err := runGroup(cmd); err == nil {
		t.Fatal("runGroup = nil, want the killed CLI's error")
	}
	if _, err := os.Stat(mark); err != nil {
		t.Fatalf("the helper never started: %v", err)
	}
	if helperBeating(t, mark) {
		t.Errorf("the helper outlived the kill and still writes %s", mark)
	}
}

// lateEOF is an empty input that ends only after wait.
type lateEOF struct{ wait time.Duration }

func (r *lateEOF) Read([]byte) (int, error) {
	time.Sleep(r.wait)
	return 0, io.EOF
}

// TestNewTreeJobRefused: a process that cannot be opened gets no job, so
// runGroup falls back to taskkill instead of ending a job it does not hold.
func TestNewTreeJobRefused(t *testing.T) {
	// 0 is the idle process and 4 the kernel's: neither can be opened.
	for _, pid := range []int{0, 4} {
		if job, ok := newTreeJob(pid); ok || job != 0 {
			t.Errorf("newTreeJob(%d) = %v, %v; want refused", pid, job, ok)
		}
	}
}

// killBound is how long the tree kill itself may take: taskkill's own
// bound, part of the documented worst case of a timed-out call (#477).
const killBound = taskkillTimeout
