package presetslive

import (
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const registry = "https://registry.npmjs.org/"

type packageJSON struct {
	Dependencies map[string]string `json:"dependencies"`
	Scripts      map[string]string `json:"scripts"`
}

type lockEntry struct {
	Version      string            `json:"version"`
	Resolved     string            `json:"resolved"`
	Integrity    string            `json:"integrity"`
	Link         bool              `json:"link"`
	Dependencies map[string]string `json:"dependencies"`
}

type lockFile struct {
	LockfileVersion int                  `json:"lockfileVersion"`
	Packages        map[string]lockEntry `json:"packages"`
}

// Protection (#419): each job installs with npm ci from a committed
// lockfile that pins its CLI at the version the preset header names, and
// every package in it at a registry tarball with a sha512 integrity, so
// neither a new release nor a swapped tarball reaches the job holding a key.
func TestLockfilesPinTheCheckedVersion(t *testing.T) {
	versions := headerVersions(t)
	for _, c := range cliJobs {
		dir := filepath.Join("..", "..", "..", ".github", "presets-live", c.job)
		pkg, lock := readFile(t, filepath.Join(dir, "package.json")), readFile(t, filepath.Join(dir, "package-lock.json"))
		for _, p := range lockProblems(pkg, lock, c.pkg, versions[c.job]) {
			t.Errorf("%s: %s", c.job, p)
		}
	}
}

func lockProblems(pkgData, lockData, name, version string) []string {
	var pkg packageJSON
	var lock lockFile
	if err := json.Unmarshal([]byte(pkgData), &pkg); err != nil {
		return []string{"package.json: " + err.Error()}
	}
	if err := json.Unmarshal([]byte(lockData), &lock); err != nil {
		return []string{"package-lock.json: " + err.Error()}
	}
	want := map[string]string{name: version}
	var problems []string
	if !maps.Equal(pkg.Dependencies, want) || len(pkg.Scripts) > 0 {
		problems = append(problems, fmt.Sprintf("package.json: dependencies %v, want only %v and no scripts", pkg.Dependencies, want))
	}
	if lock.LockfileVersion != 3 || !maps.Equal(lock.Packages[""].Dependencies, want) {
		problems = append(problems, fmt.Sprintf("package-lock.json: lockfileVersion 3 with root dependencies %v wanted", want))
	}
	if got := lock.Packages["node_modules/"+name].Version; got != version {
		problems = append(problems, fmt.Sprintf("package-lock.json: %s at %q, want %s", name, got, version))
	}
	return append(problems, entryProblems(lock.Packages)...)
}

// entryProblems wants every installed package to be a registry tarball
// with a sha512 integrity, never a link, git or file dependency.
func entryProblems(packages map[string]lockEntry) []string {
	paths := make([]string, 0, len(packages))
	for p := range packages {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	var problems []string
	for _, p := range paths {
		e := packages[p]
		if p == "" {
			continue
		}
		if e.Link || !strings.HasPrefix(e.Resolved, registry) || !strings.HasPrefix(e.Integrity, "sha512-") {
			problems = append(problems, fmt.Sprintf("package-lock.json: %s is not a registry tarball with a sha512 integrity", p))
		}
	}
	return problems
}

func TestLockProblems(t *testing.T) {
	const pkg = `{"dependencies":{"@o/cli":"1.2.3"}}`
	entry := `"node_modules/@o/cli":{"version":"1.2.3","resolved":"https://registry.npmjs.org/@o/cli/-/cli-1.2.3.tgz","integrity":"sha512-abc"}`
	lock := func(root, entries string) string {
		return `{"lockfileVersion":3,"packages":{"":{"dependencies":` + root + `},` + entries + `}}`
	}
	good := lock(`{"@o/cli":"1.2.3"}`, entry)
	tests := []struct{ name, pkg, lock, want string }{
		{"pinned", pkg, good, ""},
		{"range in package.json", `{"dependencies":{"@o/cli":"^1.2.3"}}`, good, "package.json"},
		{"extra dependency", `{"dependencies":{"@o/cli":"1.2.3","x":"1.0.0"}}`, good, "package.json"},
		{"scripts", `{"dependencies":{"@o/cli":"1.2.3"},"scripts":{"preinstall":"curl x"}}`, good, "no scripts"},
		{"stale lock root", pkg, lock(`{"@o/cli":"1.2.2"}`, entry), "root dependencies"},
		{"stale lock entry", pkg, lock(`{"@o/cli":"1.2.3"}`, strings.Replace(entry, `"version":"1.2.3"`, `"version":"1.2.2"`, 1)), "at \"1.2.2\""},
		{"no integrity", pkg, lock(`{"@o/cli":"1.2.3"}`, strings.Replace(entry, `"integrity":"sha512-abc"`, `"integrity":""`, 1)), "sha512"},
		{"sha1 integrity", pkg, lock(`{"@o/cli":"1.2.3"}`, strings.Replace(entry, "sha512-abc", "sha1-abc", 1)), "sha512"},
		{"other registry", pkg, lock(`{"@o/cli":"1.2.3"}`, strings.Replace(entry, registry, "https://evil.example/", 1)), "registry tarball"},
		{"git dependency", pkg, lock(`{"@o/cli":"1.2.3"}`, entry+`,"node_modules/x":{"resolved":"git+ssh://git@github.com/x/x.git","integrity":"sha512-x"}`), "node_modules/x"},
		{"linked package", pkg, lock(`{"@o/cli":"1.2.3"}`, entry+`,"node_modules/y":{"link":true,"resolved":"https://registry.npmjs.org/y.tgz","integrity":"sha512-y"}`), "node_modules/y"},
		{"old lockfile", pkg, strings.Replace(good, `"lockfileVersion":3`, `"lockfileVersion":1`, 1), "lockfileVersion"},
		{"not JSON", pkg, "{", "package-lock.json"},
	}
	for _, tt := range tests {
		got := strings.Join(lockProblems(tt.pkg, tt.lock, "@o/cli", "1.2.3"), "\n")
		if (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
			t.Errorf("%s: problems %q, want %q", tt.name, got, tt.want)
		}
	}
}
