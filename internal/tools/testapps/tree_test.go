package testapps

import (
	"bytes"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
)

var variants = []string{"vulnerable", "safe"}

// checkVariants reports anything in an app directory besides expected.json
// and the two variant directories, and any variant that is not a flat set of
// source files of the app's language, under maxAppLines, with the same names
// in both variants.
func checkVariants(fsys fs.FS, dir, ext string) []string {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", dir, err)}
	}
	var problems []string
	for _, e := range entries {
		want := e.Name() == expectedFile && e.Type().IsRegular() || slices.Contains(variants, e.Name()) && e.IsDir()
		if !want {
			problems = append(problems, fmt.Sprintf("%s/%s: an app holds only %s, vulnerable/ and safe/", dir, e.Name(), expectedFile))
		}
	}
	var names [][]string
	for _, v := range variants {
		got, p := checkVariant(fsys, path.Join(dir, v), ext)
		names, problems = append(names, got), append(problems, p...)
	}
	if !slices.Equal(names[0], names[1]) {
		problems = append(problems, fmt.Sprintf("%s: safe/ must hold the same files as vulnerable/ (%v vs %v)", dir, names[1], names[0]))
	}
	return problems
}

// buildFile is the one build file a variant may hold, so the sandbox can
// build the app offline (#23), and appDockerfile its only allowed content:
// the pinned BusyBox the sandbox already trusts (sandbox.CanaryImage, kept
// in step by TestEveryTestAppBuilds there) and a COPY. Nothing runs at
// build time, and both variants hold the same bytes, so the file says
// nothing about which one is vulnerable. An offline build cannot install
// an app's runtime or libraries, so the image holds the app but cannot
// serve it until a registry mirror exists (#277).
const (
	buildFile     = "Dockerfile"
	appDockerfile = "FROM docker.io/library/busybox@sha256:a7dbc319b1438115a207e11930dc4bb3e643dcb3ec0bdd694bb36cd8fad289ec\nCOPY . /app\n"
)

// checkBuildFile reports a variant's Dockerfile that is not the shared one.
func checkBuildFile(fsys fs.FS, name string, e fs.DirEntry) []string {
	if !e.Type().IsRegular() {
		return []string{name + ": only regular files (no directories or symlinks)"}
	}
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", name, err)}
	}
	if string(data) != appDockerfile {
		return []string{name + ": a test app's Dockerfile must be exactly the shared one (pinned BusyBox, COPY . /app)"}
	}
	return nil
}

// checkVariant returns the sorted file names of one variant and its problems.
func checkVariant(fsys fs.FS, dir, ext string) ([]string, []string) {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil {
		return nil, []string{fmt.Sprintf("%s: %v", dir, err)}
	}
	var names, problems []string
	lines, sources := 0, 0
	live := liveApps[path.Base(path.Dir(dir))]
	for _, e := range entries {
		name := path.Join(dir, e.Name())
		if p, ok := checkLiveEntry(fsys, dir, e, live); ok {
			names, problems = append(names, e.Name()), append(problems, p...)
			continue
		}
		if e.Name() == buildFile {
			names, problems = append(names, e.Name()), append(problems, checkBuildFile(fsys, name, e)...)
			continue
		}
		if why := rejectSource(e, ext); why != "" {
			problems = append(problems, fmt.Sprintf("%s: %s", name, why))
			continue
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, []string{fmt.Sprintf("%s: %v", name, err)}
		}
		if bytes.Contains(data, []byte("//go:generate")) {
			problems = append(problems, name+": a //go:generate directive would run a program from the apps")
		}
		names, lines, sources = append(names, e.Name()), lines+bytes.Count(data, []byte("\n")), sources+1
	}
	if sources == 0 {
		problems = append(problems, dir+": no source files")
	}
	if lines >= maxAppLines {
		problems = append(problems, fmt.Sprintf("%s: %d lines, an app must stay under %d", dir, lines, maxAppLines))
	}
	return names, problems
}

// rejectSource says why a variant entry is not allowed. Only flat source
// files of the app's language pass, so a manifest or lockfile (go.mod,
// go.sum, composer.json, composer.lock, requirements.txt, package.json,
// pom.xml, build.gradle.kts, build.sbt, *.csproj, Gemfile, Cargo.toml,
// mix.exs, tsconfig.json),
// install hook, script, vendored tree or another language's file never
// lands next to the apps; names a test runner or installer picks up on its
// own are refused as well.
func rejectSource(e fs.DirEntry, ext string) string {
	name := e.Name()
	switch {
	case !e.Type().IsRegular():
		return "only regular files (no directories or symlinks)"
	case path.Ext(name) != ext:
		return fmt.Sprintf("only %s source files", ext)
	case runnerCollected(name):
		return "a test runner or installer would pick this file up"
	}
	return ""
}

// loadedByName are lower-case source file names a tool loads or runs on
// its own: setuptools, pytest and nox hooks, cargo's build script,
// Bundler's gems.rb, rake's Rakefile.rb, node's test.js, gulp and grunt.
var loadedByName = map[string]bool{
	"setup.py": true, "conftest.py": true, "noxfile.py": true,
	"build.rs": true, "gems.rb": true, "rakefile.rb": true,
	"test.js": true, "gulpfile.js": true, "gruntfile.js": true,
}

// loadedSuffixes end the lower-cased base name of a file a tool loads by
// its name: vite, vitest, jest and webpack configs, karma and wdio .conf
// files, vitest workspaces, and the test files Jest, Vitest, Mocha, Go,
// RSpec and Minitest collect.
var loadedSuffixes = []string{".config", ".conf", ".workspace", ".test", "-test", ".spec", "_test", "_spec"}

// runnerCollected reports a file a test runner, installer or build tool
// picks up by its name. Names and separator patterns are compared lower
// case, since a case-insensitive disk (Windows, macOS) serves Vite.Config.ts
// as vite.config.ts. The camel-case patterns (Test*, *Tests, *TestCase,
// *Test, *IT, *Suite, *Spec) stay case-sensitive: there the case is the
// signal, and lower-casing them would refuse audit.java or latest.go.
func runnerCollected(name string) bool {
	lower := strings.ToLower(name)
	lowerBase := strings.TrimSuffix(lower, path.Ext(lower))
	base := strings.TrimSuffix(name, path.Ext(name))
	switch {
	case loadedByName[lower], strings.HasPrefix(name, "."), strings.HasPrefix(lowerBase, "test_"):
		return true
	case slices.ContainsFunc(loadedSuffixes, func(s string) bool { return strings.HasSuffix(lowerBase, s) }):
		return true
	case strings.HasPrefix(base, "Test"): // JUnit collects Test*.java
		return true
	}
	for _, s := range []string{"Tests", "TestCase", "Test", "IT", "Suite", "Spec"} { // JUnit, xUnit, PHPUnit, Failsafe, ScalaTest, Kotest
		if strings.HasSuffix(base, s) {
			return true
		}
	}
	return false
}
