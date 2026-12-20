//go:build windows

package gateway

import "syscall"

// The three job object calls take only handles and integers, so they need
// neither unsafe nor golang.org/x/sys. kernel32.dll is loaded in every
// process, so its name never searches a directory.
var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObject    = kernel32.NewProc("CreateJobObjectW")
	procAssignProcessToJob = kernel32.NewProc("AssignProcessToJobObject")
	procTerminateJobObject = kernel32.NewProc("TerminateJobObject")
)

// processSetQuota is PROCESS_SET_QUOTA, which the syscall package lacks;
// AssignProcessToJobObject needs it with PROCESS_TERMINATE.
const processSetQuota = 0x0100

// newTreeJob puts the process pid in a new job object. Every process it
// starts from then on is in the job too, whatever happens to its parent.
// The caller must hold a handle on the process, so the ID is still its own,
// and must close the job, which kills nothing. It is false when Windows
// refuses; taskkill is then the only tree kill.
func newTreeJob(pid int) (syscall.Handle, bool) {
	proc, err := syscall.OpenProcess(processSetQuota|syscall.PROCESS_TERMINATE, false, uint32(pid)) //nolint:gosec // G115: a process ID is a DWORD
	if err != nil {
		return 0, false
	}
	defer syscall.CloseHandle(proc) //nolint:errcheck // closing a handle; nothing to do on error
	job, _, _ := procCreateJobObject.Call(0, 0)
	if job == 0 {
		return 0, false
	}
	if ok, _, _ := procAssignProcessToJob.Call(job, uintptr(proc)); ok == 0 {
		_ = syscall.CloseHandle(syscall.Handle(job))
		return 0, false
	}
	return syscall.Handle(job), true
}

// killTreeJob ends every process in job at once, inside the kernel: no
// program starts and no tree is walked, so load cannot make it time out.
func killTreeJob(job syscall.Handle) {
	_, _, _ = procTerminateJobObject.Call(uintptr(job), 1)
}
