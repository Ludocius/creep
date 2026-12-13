package gateway

import (
	"errors"
	"io/fs"
	"os/exec"
	"slices"
	"testing"
)

// Security (#487 review A3): a PATH entry, or the parent of an absolute
// program, that is a link or junction to a share is resolved and refused
// before find stats anything through it. Every call is recorded, so the
// order (resolve, then find, then resolve the program) is pinned.
func TestResolveProgramRefusesLinkedNetworkDirs(t *testing.T) {
	const (
		root = `C:\creep-fake`
		link = root + `\link` // a junction to \\creep-test-host\share\bin
		bin  = root + `\bin`
		cli  = bin + `\creep-cli.exe`
	)
	tests := []struct {
		name, path, program string
		want                []string
	}{
		{"PATH entry links to a share", link + ";" + bin, "creep-cli", []string{
			"lstat " + root, "lstat " + link, "readlink " + link,
			"lstat " + root, "lstat " + bin, "find " + bin + `\creep-cli`,
			"lstat " + root, "lstat " + bin, "lstat " + cli,
		}},
		{"absolute program under a link to a share", "", link + `\creep-cli.exe`, []string{
			"lstat " + root, "lstat " + link, "readlink " + link,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []string
			record := func(op, p string) { calls = append(calls, op+" "+p) }
			pfs := programFS{
				path: tt.path,
				find: noNetworkStat(t, func(p string) (string, error) {
					record("find", p)
					if p == bin+`\creep-cli` {
						return cli, nil
					}
					return "", exec.ErrNotFound
				}),
				lstat: noNetworkStat(t, func(p string) (fs.FileInfo, error) {
					record("lstat", p)
					switch p {
					case link:
						return fakeInfo{fs.ModeSymlink}, nil
					case root, bin:
						return fakeInfo{fs.ModeDir}, nil
					case cli:
						return fakeInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}),
				readlink: noNetworkStat(t, func(p string) (string, error) {
					record("readlink", p)
					return `\\creep-test-host\share\bin`, nil
				}),
			}
			// The fake program does not exist on disk, so checkOutside
			// fails after the recorded calls: only the calls matter here.
			if _, err := pfs.resolveProgram(tt.program, t.TempDir()); !errors.Is(err, ErrCommand) {
				t.Fatalf("resolveProgram = %v, want ErrCommand", err)
			}
			if !slices.Equal(calls, tt.want) {
				t.Errorf("calls:\n%q\nwant:\n%q", calls, tt.want)
			}
		})
	}
}
