package gateway

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// lookPath keeps exec.LookPath's order and its refusal of a match in a
// relative or empty PATH entry (exec.ErrDot), on every platform. Entries
// reach find only as final absolute directories.
func TestLookPathOrderAndErrDot(t *testing.T) {
	abs, work := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(work, "rel"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	final := func(p string) string {
		t.Helper()
		f, err := osProgramFS().finalPath(p)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	absF, relF, dotF := final(abs), final(filepath.Join(work, "rel")), final(work)
	list := func(dirs ...string) string { return strings.Join(dirs, string(os.PathListSeparator)) }
	tests := []struct {
		name, path string
		has        map[string]bool // final directories that hold the program
		want       string
		wantErr    error
	}{
		{"absolute entry", list(abs), map[string]bool{absF: true}, abs, nil},
		{"first match wins", list(abs, "rel"), map[string]bool{absF: true, relF: true}, abs, nil},
		{"relative entry first", list("rel", abs), map[string]bool{absF: true, relF: true}, "", exec.ErrDot},
		{"empty entry is the current directory", list("", abs), map[string]bool{dotF: true, absF: true}, "", exec.ErrDot},
		{"missing entry is skipped", list(filepath.Join(abs, "missing"), abs), map[string]bool{absF: true}, abs, nil},
		{"not found", list(abs, "rel"), nil, "", exec.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pfs := osProgramFS()
			pfs.path = tt.path
			pfs.find = func(p string) (string, error) {
				if tt.has[filepath.Dir(p)] {
					return p, nil
				}
				return "", exec.ErrNotFound
			}
			got, err := pfs.lookPath("creep-cli")
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("lookPath = %q, %v; want %v", got, err, tt.wantErr)
				}
				return
			}
			if err != nil || filepath.Dir(got) != tt.want {
				t.Fatalf("lookPath = %q, %v; want a program in %q", got, err, tt.want)
			}
		})
	}
}
