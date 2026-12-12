package gateway

import (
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

// TestTaskkillEnv (#477): taskkill gets SystemDrive from its own path and
// nothing else of the operator's environment.
func TestTaskkillEnv(t *testing.T) {
	t.Setenv("SystemDrive", `\attacker\share`)
	tests := []struct {
		bin  string
		want []string
	}{
		{`C:\Windows\System32\taskkill.exe`, []string{"SystemDrive=C:"}},
		{`D:\WinNT\System32\taskkill.exe`, []string{"SystemDrive=D:"}},
	}
	for _, tt := range tests {
		if got := taskkillEnv(tt.bin); !slices.Equal(got, tt.want) {
			t.Errorf("taskkillEnv(%q) = %q, want %q", tt.bin, got, tt.want)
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

// killBound is how long the tree kill itself may take: taskkill's own
// bound, part of the documented worst case of a timed-out call (#477).
const killBound = taskkillTimeout
