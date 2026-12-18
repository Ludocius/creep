package selfupdate

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ManagedError means a package manager installed the binary; creep update
// never overwrites it and names the manager's own command instead.
type ManagedError struct {
	Manager string
	Command string
}

func (e *ManagedError) Error() string {
	return fmt.Sprintf("this creep was installed by %s; update it with: %s", e.Manager, e.Command)
}

// managedBy returns the manager that owns the real path of the binary, or
// nil. goInstalled is true for a build from the module proxy; gobins are
// the directories go install writes to (GOBIN, each GOPATH's bin).
func managedBy(real string, goInstalled bool, gobins []string) *ManagedError {
	p := "/" + strings.ToLower(filepath.ToSlash(real))
	switch {
	case strings.Contains(p, "/caskroom/"), strings.Contains(p, "/cellar/"), strings.Contains(p, "/homebrew/"), strings.Contains(p, "/linuxbrew/"):
		return &ManagedError{Manager: "Homebrew", Command: "brew upgrade --cask Ludocius/creep/creep"}
	case strings.Contains(p, "/scoop/apps/creep/"), scoopApp.MatchString(p), scoopRecords(filepath.Dir(real)):
		return &ManagedError{Manager: "Scoop", Command: "scoop update creep"}
	}
	if goInstalled || inGoBin(real, gobins) {
		return &ManagedError{Manager: "go install", Command: "go install github.com/Ludocius/creep/cmd/creep@latest"}
	}
	return nil
}

// scoopApp is Scoop's layout under any root ($SCOOP, root_path, a global
// install), matched on the lower-case slash path:
// <root>/apps/creep/<version or current>/creep.exe. A version starts with a
// digit, so a hand-placed apps/creep/bin/creep is not taken for Scoop.
var scoopApp = regexp.MustCompile(`/apps/creep/(current|v?[0-9][^/]*)/creep(\.exe)?$`)

// scoopRecords reports Scoop's own files beside the binary: every app
// version directory Scoop installs holds manifest.json and install.json,
// whatever its root is called.
func scoopRecords(dir string) bool {
	for _, name := range []string{"manifest.json", "install.json"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	return true
}

func inGoBin(real string, gobins []string) bool {
	dir := filepath.Dir(real)
	for _, b := range gobins {
		if b != "" && samePath(dir, filepath.Clean(b)) {
			return true
		}
	}
	return false
}

func samePath(a, b string) bool {
	if filepath.Separator == '\\' {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// goBins lists where go install writes, from the environment: GOBIN, else
// the bin directory of each GOPATH entry, else ~/go/bin.
func goBins(getenv func(string) string, home string) []string {
	if b := getenv("GOBIN"); b != "" {
		return []string{b}
	}
	gopath := getenv("GOPATH")
	if gopath == "" && home != "" {
		gopath = filepath.Join(home, "go")
	}
	var bins []string
	for _, p := range filepath.SplitList(gopath) {
		if p != "" {
			bins = append(bins, filepath.Join(p, "bin"))
		}
	}
	return bins
}
