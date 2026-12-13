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
// relative or empty PATH entry (exec.ErrDot), on every platform.
func TestLookPathOrderAndErrDot(t *testing.T) {
	abs := t.TempDir()
	list := func(dirs ...string) string { return strings.Join(dirs, string(os.PathListSeparator)) }
	tests := []struct {
		name, path string
		has        map[string]bool // directories that hold the program
		want       string
		wantErr    error
	}{
		{"absolute entry", list(abs), map[string]bool{abs: true}, abs, nil},
		{"first match wins", list(abs, "rel"), map[string]bool{abs: true, "rel": true}, abs, nil},
		{"relative entry first", list("rel", abs), map[string]bool{abs: true, "rel": true}, "", exec.ErrDot},
		{"empty entry is the current directory", string(os.PathListSeparator) + abs, map[string]bool{".": true, abs: true}, "", exec.ErrDot},
		{"not found", list(abs, "rel"), nil, "", exec.ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pfs := programFS{path: tt.path, find: func(p string) (string, error) {
				if tt.has[filepath.Dir(p)] {
					return p, nil
				}
				return "", exec.ErrNotFound
			}}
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
