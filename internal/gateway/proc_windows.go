//go:build windows

package gateway

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// taskkillTimeout bounds the tree kill, so a hung taskkill cannot hold
// the call long past its own timeout.
const taskkillTimeout = 10 * time.Second

// runGroup runs the model CLI so that a timeout or the output cap kills it
// and every process it started, such as the node.exe an npm .cmd shim runs
// under cmd.exe. After a normal exit nothing is killed (residual, threat
// model C3; #226).
func runGroup(cmd *exec.Cmd) error {
	var t cliTree
	cmd.Cancel = func() error { return t.kill(cmd) }
	if err := t.start(cmd); err != nil {
		return err
	}
	defer t.close()
	return cmd.Wait() // returns only after Cancel has
}

// cliTree kills a CLI and what it started, with two kills that cover each
// other (#756, ADR 0014):
//   - taskkill /T /F walks the tree by parent process ID, so it also finds
//     a child started before the CLI was in its job, but it is a program
//     that can fail or pass taskkillTimeout on a loaded host;
//   - the CLI's job object then ends everything started after the CLI
//     joined it, right after the start, however taskkill went.
//
// Windows reuses an ID once every handle on the process is closed, and
// os/exec closes its own as soon as the CLI exits, which can be before
// Cancel runs (the cap fires while the pipe still drains). So pin, a second
// handle opened while the ID is still the CLI's, holds the ID until close,
// and taskkill runs only while it is held.
type cliTree struct {
	mu  sync.Mutex // held by start, so a kill waits for pin and job
	pin *os.Process
	job syscall.Handle // 0 when Windows refused it
}

// start starts cmd and joins it to its job.
func (t *cliTree) start(cmd *exec.Cmd) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := cmd.Start(); err != nil {
		return err
	}
	t.job, _ = newTreeJob(cmd.Process.Pid)
	if p, err := os.FindProcess(cmd.Process.Pid); err == nil {
		t.pin = p
	}
	return nil
}

// kill runs taskkill first: it finds no tree under a process that has
// exited. The CLI is killed directly last, in case neither kill could run.
func (t *cliTree) kill(cmd *exec.Cmd) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pin != nil {
		ctx, cancel := context.WithTimeout(context.Background(), taskkillTimeout)
		_ = taskkillTree(ctx, t.pin.Pid) // the job's kill follows either way
		cancel()
	}
	if t.job != 0 {
		killTreeJob(t.job)
	}
	return cmd.Process.Kill()
}

// close closes both handles once Wait has returned; it kills nothing.
func (t *cliTree) close() {
	if t.pin != nil {
		_ = t.pin.Release()
	}
	if t.job != 0 {
		_ = syscall.CloseHandle(t.job)
	}
}

// taskkillTree runs taskkill.exe from System32 by absolute path, with fixed
// arguments, no shell, only the environment taskkillCmd gives it (os/exec
// adds SYSTEMROOT) and System32 as its working directory, so the
// operator's current directory is not on its DLL search path. It fails when
// taskkill may not run, exits non-zero or outlives ctx.
func taskkillTree(ctx context.Context, pid int) error {
	bin, ok := taskkillPath(os.Getenv("SystemRoot"))
	if !ok {
		return errors.New("taskkill: SystemRoot is not on a drive letter")
	}
	return taskkillCmd(ctx, bin, pid).Run()
}

// taskkillCmd is the tree kill of pid: bin with fixed arguments, bin's own
// directory, and SystemDrive from bin's drive letter as the whole
// environment, never the operator's. Without SystemDrive taskkill takes 4
// to 12 seconds before it kills anything, often past taskkillTimeout under
// load, and the tree outlived the call (#477); with it, under half a second
// on an idle host.
func taskkillCmd(ctx context.Context, bin string, pid int) *exec.Cmd {
	// G204: a fixed system program and a numeric process ID.
	kill := exec.CommandContext(ctx, bin, "/T", "/F", "/PID", strconv.Itoa(pid)) //nolint:gosec // G204, see above
	kill.Dir = filepath.Dir(bin)
	kill.Env = []string{"SystemDrive=" + filepath.VolumeName(bin)}
	return kill
}

// taskkillPath is taskkill.exe under the Windows directory root, which must
// be an absolute path on a drive letter: a relative, UNC or \\?\ root runs
// nothing, so taskkill never comes from the current directory or a share.
func taskkillPath(root string) (string, bool) {
	vol := filepath.VolumeName(root)
	if len(vol) != 2 || vol[1] != ':' || !filepath.IsAbs(root) {
		return "", false
	}
	return filepath.Join(root, "System32", "taskkill.exe"), true
}
