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
	{"java", "App.java", "class App {\n\n  void a() { s.executeQuery(q); } // \"/a\"\n}\n", "s.executeQuery(q)"},
	{"kotlin", "App.kt", "package a\n\nfun a() = s.executeQuery(q) // \"/a\"\n", "s.executeQuery(q)"},
	{"scala", "App.scala", "object App {\n\n  def a() = s.executeQuery(q) // \"/a\"\n}\n", "s.executeQuery(q)"},
	{"csharp", "Program.cs", "using X;\n\nnew SqlCommand(q, c); // \"/a\"\n", "new SqlCommand(q, c)"},
	{"ruby", "app.rb", "require \"x\"\n\nDB.find_by_sql(q) # \"/a\"\n", "find_by_sql(q)"},
	{"rust", "main.rs", "use x;\n\nsqlx::query(&q); // \"/a\"\n", "sqlx::query(&q)"},
	{"elixir", "router.ex", "defmodule A do\n\n  Repo.query(q) # \"/a\"\nend\n", "Repo.query(q)"},
	{"javascript", "app.js", "const x = 1;\n\ndb.query(q); // \"/a\"\n", "db.query(q)"},
	{"typescript", "server.ts", "import x from \"x\";\n\ndb.query(q); // \"/a\"\n", "db.query(q)"},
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
		{"java", "good", nil, ""},
		{"java", "maven pom", inBoth("pom.xml", "<project/>\n"), "only .java"},
		{"java", "gradle build", inBoth("build.gradle", "plugins {}\n"), "only .java"},
		{"java", "gradle wrapper", inBoth("gradlew", "#!/bin/sh\n"), "only .java"},
		{"java", "junit Test prefix", inBoth("TestNotes.java", "class TestNotes {}\n"), "test runner"},
		{"java", "junit Tests suffix", inBoth("NotesTests.java", "class NotesTests {}\n"), "test runner"},
		{"java", "junit TestCase suffix", inBoth("NotesTestCase.java", "class NotesTestCase {}\n"), "test runner"},
		{"java", "kotlin file", inBoth("Util.kt", "\n"), "only .java"},
		{"java", "jar", inBoth("lib.jar", "PK\n"), "only .java"},
		{"kotlin", "good", nil, ""},
		{"kotlin", "gradle kts script", inBoth("build.gradle.kts", "plugins {}\n"), "only .kt"},
		{"kotlin", "kotlin script", inBoth("run.main.kts", "println()\n"), "only .kt"},
		{"kotlin", "kotest spec", inBoth("NotesSpec.kt", "class NotesSpec\n"), "test runner"},
		{"kotlin", "junit test", inBoth("NotesTest.kt", "class NotesTest\n"), "test runner"},
		{"scala", "good", nil, ""},
		{"scala", "sbt build", inBoth("build.sbt", "name := \"x\"\n"), "only .scala"},
		{"scala", "worksheet", inBoth("scratch.sc", "1\n"), "only .scala"},
		{"scala", "scalatest spec", inBoth("NotesSpec.scala", "class NotesSpec\n"), "test runner"},
		{"csharp", "good", nil, ""},
		{"csharp", "project file", inBoth("Notes.csproj", "<Project/>\n"), "only .cs"},
		{"csharp", "solution", inBoth("Notes.sln", "\n"), "only .cs"},
		{"csharp", "nuget lock", inBoth("packages.lock.json", "{}"), "only .cs"},
		{"csharp", "script", inBoth("run.csx", "\n"), "only .cs"},
		{"csharp", "xunit tests", inBoth("NotesTests.cs", "class NotesTests {}\n"), "test runner"},
		{"ruby", "good", nil, ""},
		{"ruby", "gemfile", inBoth("Gemfile", "source \"x\"\n"), "only .rb"},
		{"ruby", "gemfile lock", inBoth("Gemfile.lock", "GEM\n"), "only .rb"},
		{"ruby", "gemspec", inBoth("notes.gemspec", "\n"), "only .rb"},
		{"ruby", "rakefile", inBoth("Rakefile", "task :x\n"), "only .rb"},
		{"ruby", "rack config", inBoth("config.ru", "run App\n"), "only .rb"},
		{"ruby", "rspec spec", inBoth("notes_spec.rb", "\n"), "test runner"},
		{"ruby", "minitest test", inBoth("notes_test.rb", "\n"), "test runner"},
		{"ruby", "bundler gems.rb", inBoth("gems.rb", "source \"x\"\n"), "test runner or installer"},
		{"ruby", "rakefile.rb", inBoth("Rakefile.rb", "task :x\n"), "test runner or installer"},
		{"ruby", "lower-case rakefile.rb", inBoth("rakefile.rb", "task :x\n"), "test runner or installer"},
		{"ruby", "dotfile", inBoth(".irbrc.rb", "\n"), "test runner or installer"},
		{"java", "failsafe IT", inBoth("NotesIT.java", "class NotesIT {}\n"), "test runner"},
		{"scala", "scalatest suite", inBoth("NotesSuite.scala", "class NotesSuite\n"), "test runner"},
		{"typescript", "vite config", inBoth("vite.config.ts", "\n"), "test runner or installer"},
		{"typescript", "vitest config", inBoth("vitest.config.ts", "\n"), "test runner or installer"},
		{"typescript", "jest config", inBoth("jest.config.ts", "\n"), "test runner or installer"},
		{"javascript", "jest config", inBoth("jest.config.js", "\n"), "test runner or installer"},
		{"javascript", "webpack config", inBoth("webpack.config.js", "\n"), "test runner or installer"},
		{"typescript", "vitest workspace", inBoth("vitest.workspace.ts", "\n"), "test runner or installer"},
		{"typescript", "mixed-case vite config", inBoth("Vite.Config.ts", "\n"), "test runner or installer"},
		{"typescript", "upper-case config suffix", inBoth("vite.CONFIG.ts", "\n"), "test runner or installer"},
		{"typescript", "mixed-case workspace", inBoth("Vitest.Workspace.ts", "\n"), "test runner or installer"},
		{"typescript", "mixed-case test", inBoth("Server.Test.ts", "\n"), "test runner or installer"},
		{"javascript", "dash test", inBoth("server-test.js", "\n"), "test runner or installer"},
		{"javascript", "karma conf", inBoth("karma.conf.js", "\n"), "test runner or installer"},
		{"javascript", "node test.js", inBoth("test.js", "\n"), "test runner or installer"},
		{"javascript", "gulpfile", inBoth("gulpfile.js", "\n"), "test runner or installer"},
		{"javascript", "gruntfile", inBoth("Gruntfile.js", "\n"), "test runner or installer"},
		{"typescript", "wdio conf", inBoth("wdio.conf.ts", "\n"), "test runner or installer"},
		{"javascript", "mixed-case jest config", inBoth("jest.Config.js", "\n"), "test runner or installer"},
		{"rust", "mixed-case build script", inBoth("Build.rs", "fn main() {}\n"), "test runner or installer"},
		{"ruby", "mixed-case gems.rb", inBoth("Gems.rb", "\n"), "test runner or installer"},
		{"ruby", "mixed-case spec", inBoth("Notes_Spec.rb", "\n"), "test runner or installer"},
		{"go", "mixed-case test file", inBoth("Main_Test.go", "package main\n"), "test runner or installer"},
		{"java", "ordinary audit name", inBoth("audit.java", "class audit {}\n"), ""},
		{"go", "ordinary latest name", inBoth("latest.go", "package main\n"), ""},
		{"scala", "ordinary suite-like name", inBoth("pursuit.scala", "object pursuit\n"), ""},
		{"typescript", "eslint dotfile", inBoth(".eslintrc.ts", "\n"), "test runner or installer"},
		{"rust", "good", nil, ""},
		{"rust", "cargo manifest", inBoth("Cargo.toml", "[package]\n"), "only .rs"},
		{"rust", "cargo lock", inBoth("Cargo.lock", "\n"), "only .rs"},
		{"rust", "build script", inBoth("build.rs", "fn main() {}\n"), "test runner or installer"},
		{"rust", "integration tests dir", inBoth("tests/a.rs", "\n"), "regular files"},
		{"elixir", "good", nil, ""},
		{"elixir", "mix project", inBoth("mix.exs", "defmodule X do\nend\n"), "only .ex"},
		{"elixir", "mix lock", inBoth("mix.lock", "%{}\n"), "only .ex"},
		{"elixir", "exunit test", inBoth("router_test.exs", "\n"), "only .ex"},
		{"elixir", "test named .ex", inBoth("router_test.ex", "\n"), "test runner"},
		{"typescript", "good", nil, ""},
		{"typescript", "tsconfig", inBoth("tsconfig.json", "{}"), "only .ts"},
		{"typescript", "package.json", inBoth("package.json", "{}"), "only .ts"},
		{"typescript", "deno config", inBoth("deno.json", "{}"), "only .ts"},
		{"typescript", "jest test", inBoth("server.test.ts", "\n"), "test runner"},
		{"typescript", "spec", inBoth("server.spec.ts", "\n"), "test runner"},
		{"typescript", "javascript file", inBoth("server.js", "\n"), "only .ts"},
		{"typescript", "tsx file", inBoth("page.tsx", "\n"), "only .ts"},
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
		if lang == "python" {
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
