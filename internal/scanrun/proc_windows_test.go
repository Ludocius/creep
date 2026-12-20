package scanrun

import (
	"context"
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

// TestTaskkillTreeKills: the tree kill exits 0 and ends the process, with
// no bound on its speed, which depends on the host's load (#756). The slow
// kill of #477 came from a missing SystemDrive, which TestTaskkillCmd pins.
func TestTaskkillTreeKills(t *testing.T) {
	ping := filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE")
	victim := exec.Command(ping, "-n", "600", "127.0.0.1")
	if err := victim.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = victim.Wait(); close(done) }()
	t.Cleanup(func() { _ = victim.Process.Kill() })
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	bin, ok := taskkillPath(os.Getenv("SystemRoot"))
	if !ok {
		t.Fatal("no taskkill under SystemRoot")
	}
	if err := taskkillCmd(ctx, bin, victim.Process.Pid).Run(); err != nil {
		t.Errorf("taskkill = %v, want exit 0", err)
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("the process outlived taskkill")
	}
}
