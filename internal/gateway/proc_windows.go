//go:build windows

package gateway

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"
)

// taskkillTimeout bounds the tree kill, so a hung taskkill cannot hold
// the call long past its own timeout.
const taskkillTimeout = 10 * time.Second

// runGroup runs the model CLI so that a timeout or the output cap kills it
// and every process it started, such as the node.exe an npm .cmd shim runs
// under cmd.exe. Two kills cover each other (#756, ADR 0014):
//   - taskkill /T /F walks the tree by parent process ID, so it also finds
//     a child started before the CLI was in its job, but it is a program
//     that can fail or pass taskkillTimeout on a loaded host;
//   - the CLI's job object then ends everything started after the CLI
//     joined it, right after the start, however taskkill went.
//
// taskkill goes first: it finds no tree under a process that has exited.
// Windows reuses an ID once every handle on the process is closed, and
// os/exec closes its own as soon as the CLI exits, which can be before
// Cancel runs (the cap fires while the pipe still drains). So a second
// handle, opened right after the start while the ID is still the CLI's,
// pins the ID until Wait has returned, and taskkill runs only while that
// pin is held. The CLI is then killed directly as well, in case neither
// could run. After a normal exit nothing is killed (residual, threat model
// C3; #226).
func runGroup(cmd *exec.Cmd) error {
	var pin atomic.Pointer[os.Process]
	var job atomic.Uintptr
	cmd.Cancel = func() error {
		if p := pin.Load(); p != nil {
			taskkillTree(p.Pid)
		}
		if j := job.Load(); j != 0 {
			killTreeJob(syscall.Handle(j))
		}
		return cmd.Process.Kill()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if j, ok := newTreeJob(cmd.Process.Pid); ok {
		job.Store(uintptr(j))
		defer syscall.CloseHandle(j) //nolint:errcheck // closing a handle; nothing to do on error
	}
	if p, err := os.FindProcess(cmd.Process.Pid); err == nil {
		pin.Store(p)
		defer p.Release() //nolint:errcheck // closing a handle; nothing to do on error
	}
	return cmd.Wait() // returns only after Cancel has
}

// taskkillTree runs taskkill.exe from System32 by absolute path, with fixed
// arguments, no shell, only the environment taskkillCmd gives it (os/exec
// adds SYSTEMROOT) and System32 as its working directory, so the
// operator's current directory is not on its DLL search path. Its result
// is ignored: the job object's kill follows either way.
func taskkillTree(pid int) {
	bin, ok := taskkillPath(os.Getenv("SystemRoot"))
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), taskkillTimeout)
	defer cancel()
	_ = taskkillCmd(ctx, bin, pid).Run()
}

// taskkillCmd is the tree kill of pid: bin with fixed arguments, bin's own
// directory, and SystemDrive from bin's drive letter as the whole
// environment, never the operator's. Without SystemDrive taskkill takes 4
// to 12 seconds before it kills anything, often past taskkillTimeout under
// load, and the tree outlived the call (#477); with it, under half a second.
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
