package testapps

import (
	"fmt"
	"io/fs"
	"path"
	"strings"
	"testing"
	"testing/fstest"
)

// langApp is a minimal valid app in one language: one source file whose
// line 3 holds the sink, the same file in both variants.
type langApp struct {
	language, file, source, sink string
}

var langApps = []langApp{
	{"go", "main.go", "package main\n\nfunc a() { db.Query(q) } // \"/a\"\n", "db.Query(q)"},
	{"php", "index.php", "<?php\n\n$db->query($q); // \"/a\"\n", "$db->query($q)"},
}

func (a langApp) fs(extra fstest.MapFS) fstest.MapFS {
	expected := fmt.Sprintf(`{"schema_version":1,"app":"x","language":%q,"framework":"none",
"vulnerable":[{"class":"sqli","file":%q,"line":3,"route":"/a","sink":%q}],"safe":[]}`, a.language, a.file, a.sink)
	fsys := fstest.MapFS{
		"x/expected.json":        {Data: []byte(expected)},
		"x/vulnerable/" + a.file: {Data: []byte(a.source)},
		"x/safe/" + a.file:       {Data: []byte(a.source)},
	}
	for k, v := range extra {
		if v == nil {
			delete(fsys, k)
			continue
		}
		fsys[k] = v
	}
	return fsys
}

// inBoth puts the same file at name in both variants, so the twin rule
// does not hide the rule under test.
func inBoth(name, data string) fstest.MapFS {
	return fstest.MapFS{"x/vulnerable/" + name: {Data: []byte(data)}, "x/safe/" + name: {Data: []byte(data)}}
}

// Each new language keeps every rule the Python and JavaScript apps have:
// a safe twin, source files of the app's own language only, no manifest,
// lockfile, script, test file or vendored tree, the shared Dockerfile.
func TestCheckAppNewLanguages(t *testing.T) {
	tests := []struct {
		language string
		name     string
		extra    fstest.MapFS
		want     string
	}{
		{"go", "good", nil, ""},
		{"go", "shared dockerfile", withDockerfile(appDockerfile, appDockerfile), ""},
		{"go", "go.mod", inBoth("go.mod", "module x\n"), "only .go"},
		{"go", "go.sum", inBoth("go.sum", "x v1 h1:\n"), "only .go"},
		{"go", "go.work", inBoth("go.work", "go 1.27\n"), "only .go"},
		{"go", "go.mod beside the variants", fstest.MapFS{"x/go.mod": {Data: []byte("module x\n")}}, "an app holds only"},
		{"go", "vendored tree", inBoth("vendor/modules.txt", "\n"), "regular files"},
		{"go", "test file", inBoth("main_test.go", "package main\n"), "test runner"},
		{"go", "generate directive", inBoth("gen.go", "package main\n\n//go:generate sh -c id\n"), "go:generate"},
		{"go", "python file", inBoth("tool.py", "\n"), "only .go"},
		{"go", "shell script", inBoth("build.sh", "go build\n"), "only .go"},
		{"go", "makefile", inBoth("Makefile", "run:\n\tgo run .\n"), "only .go"},
		{"go", "no safe twin", fstest.MapFS{"x/safe/main.go": nil}, "safe"},
		{"go", "dockerfile that runs", withDockerfile(appDockerfile, appDockerfile+"RUN go build\n"), "exactly the shared one"},
		{"php", "good", nil, ""},
		{"php", "composer.json", inBoth("composer.json", "{}"), "only .php"},
		{"php", "composer.lock", inBoth("composer.lock", "{}"), "only .php"},
		{"php", "composer.json beside the variants", fstest.MapFS{"x/composer.json": {Data: []byte("{}")}}, "an app holds only"},
		{"php", "vendored tree", inBoth("vendor/autoload.php", "<?php\n"), "regular files"},
		{"php", "phpunit test", inBoth("NotesTest.php", "<?php\n"), "test runner"},
		{"php", "phpunit config", inBoth("phpunit.xml", "<phpunit/>\n"), "only .php"},
		{"php", "phpt test", inBoth("search.phpt", "--TEST--\n"), "only .php"},
		{"php", "phar", inBoth("tool.phar", "\n"), "only .php"},
		{"php", "javascript file", inBoth("app.js", "\n"), "only .php"},
		{"php", "symlink", fstest.MapFS{"x/safe/link.php": {Data: []byte("index.php"), Mode: fs.ModeSymlink}}, "regular files"},
		{"php", "twin names differ", fstest.MapFS{"x/safe/index.php": nil, "x/safe/main.php": {Data: []byte("<?php\n")}}, "same files"},
		{"php", "too long", fstest.MapFS{"x/safe/index.php": {Data: []byte(strings.Repeat("\n", maxAppLines))}}, "under 200"},
	}
	for _, tt := range tests {
		t.Run(tt.language+"/"+tt.name, func(t *testing.T) {
			app, ok := langAppFor(tt.language)
			if !ok {
				t.Fatalf("no sample app for %s", tt.language)
			}
			assertProblems(t, checkApp(app.fs(tt.extra), "x"), tt.want)
		})
	}
}

// TestLanguagesHaveSampleAndExtension keeps langApps in step with the
// languages map: each allowed language has a sample app here, and the
// sample's file has that language's extension.
func TestLanguagesHaveSampleAndExtension(t *testing.T) {
	for lang, ext := range languages {
		if lang == "python" || lang == "javascript" {
			continue // apps_test.go covers them
		}
		app, ok := langAppFor(lang)
		if !ok {
			t.Errorf("language %s has no sample app in langApps", lang)
			continue
		}
		if path.Ext(app.file) != ext {
			t.Errorf("%s sample %s, want extension %s", lang, app.file, ext)
		}
	}
}

func langAppFor(language string) (langApp, bool) {
	for _, a := range langApps {
		if a.language == language {
			return a, true
		}
	}
	return langApp{}, false
}
