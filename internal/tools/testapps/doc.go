// Package testapps guards the deliberately vulnerable apps in testdata/apps.
//
// creep needs, for every vulnerability class it claims, a small vulnerable
// app and a safe twin, to measure both detection and false positives. The
// apps are a recall corpus, not framework coverage: creep reads every
// language alike (ADR 0017), and the apps span several languages so the
// recall gate is not measured on one language family (#773). Those
// apps are only data: the go command never builds testdata, and the tests in
// this package keep them that way and keep their expected findings honest.
// The package has no product code and the layers table (internal/tools/*)
// keeps it out of the binary.
//
// Layout, one directory per app:
//
//	testdata/apps/<app>/expected.json
//	testdata/apps/<app>/vulnerable/<source files> and Dockerfile
//	testdata/apps/<app>/safe/<source files, same names> and Dockerfile
//
// The expected findings live beside the two variants, not inside them, so a
// scan of either variant never sees them. The source files carry the same
// neutral header in both variants, so nothing in the scanned text says which
// one is vulnerable.
//
// expected.json, schema_version 1 (decoded strictly, unknown fields fail):
//
//	{
//	  "schema_version": 1,
//	  "app": "<directory name>",
//	  "language": one of the languages map (python, javascript, typescript,
//	              go, php, java, kotlin, scala, csharp, ruby, rust, elixir),
//	  "framework": "<free text: the library the app is written against, or none>",
//	  "vulnerable": [{"class", "file", "line", "route", "sink"}, ...],
//	  "safe": []
//	}
//
// class is one of a closed set (see classes in the tests); file is relative to
// the variant directory; line is 1-based and must contain sink verbatim, so a
// stale line number fails; route must appear verbatim in the file. A finding
// list for safe must be present and empty. Adding a field or a class is a
// schema change: bump schema_version.
//
// The apps never run outside the sandbox. TestAppsMatchExpected rejects
// anything but source files of the app's language, expected.json and one
// Dockerfile per variant whose bytes are exactly the shared one (the pinned
// BusyBox and COPY . /app, so nothing runs at build time; #23): no package
// manifests or lockfiles (go.mod, composer.json, pom.xml, Gemfile, gems.rb,
// Cargo.toml, mix.exs, *.csproj and the like), install hooks or build
// scripts (build.rs, Rakefile.rb, *.kts, *.sbt, *.exs, config.ru), tool
// configs loaded by name (*.config.ts, *.config.js, *.workspace.ts,
// dotfiles; names compared in any case), compose files, other build or
// run scripts, test files a runner of the app's language would collect,
// another language's files, a //go:generate directive, or symlinks. The go command never builds a testdata tree, so
// a Go app's files are data too. Only the sandbox builds that Dockerfile,
// offline (internal/sandbox TestEveryTestAppBuilds and
// TestRealTestAppsBuild).
// TestNothingExecutesApps fails when a Makefile, Justfile, Taskfile,
// workflow, composite action, Dockerfile or Containerfile, compose file,
// package.json (its scripts run under npm), pre-commit or GoReleaser config,
// dev container file, VS Code tasks.json or shell script mentions
// testdata/apps (base names in any case, and inside every testdata tree but
// the apps and testdata/replay), when a //go:generate directive names it, or
// when Go code that can start programs (os/exec, syscall, os.StartProcess)
// names it. Like make budget, it is a static backstop that reads text;
// review stays required. TestClassesMatchCalibrate keeps the classes in step
// with calibrate.Classes().
package testapps
