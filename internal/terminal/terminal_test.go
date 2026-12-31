package terminal

import (
	"os"
	"path/filepath"
	"testing"
)

// A pipe, a file, a closed file and the null device, which is a character
// device as a terminal is, are no terminal.
func TestNotATerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	file, err := os.Create(filepath.Join(t.TempDir(), "f"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	closed, err := os.Create(filepath.Join(t.TempDir(), "closed"))
	if err != nil {
		t.Fatal(err)
	}
	closed.Close()
	for name, f := range map[string]*os.File{"pipe": w, "null device": null, "file": file, "closed": closed, "nil": nil} {
		t.Run(name, func(t *testing.T) {
			if info, ok := Look(f); ok || info != (Info{}) {
				t.Errorf("%+v, %v: not a terminal", info, ok)
			}
		})
	}
}

// BenchmarkLook is what following a resize costs per redraw (ADR 0049).
// Run it on a terminal: a pipe answers sooner.
func BenchmarkLook(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		Look(os.Stderr)
	}
}
