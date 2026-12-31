// Command doclint checks that the facts the documentation states about the
// repository still hold, so docs cannot drift from the code unnoticed.
//
// It reads README.md, AGENTS.md, CONTRIBUTING.md, SECURITY.md,
// GOVERNANCE.md and docs/**/*.md, each only as a plain file of at most
// 1 MiB, and checks (#437): relative links and #anchors resolve the way
// GitHub renders them; every backticked Test, Fuzz or Benchmark name is
// declared in a _test.go (superseded ADRs aside); the ADR index in
// docs/architecture.md has one row per ADR file, with the ADR's own status
// when it has a Status column; and every "N required checks" in AGENTS.md
// equals the required status checks of .github/rulesets/main.json; every
// trust-boundary package of docs/threat-model.md has its exact entry in the
// Security-sensitive section of .github/CODEOWNERS, whose entries all match a
// path (#434). Two caps keep the docs reviewable (#436): AGENTS.md Current
// state holds at most 10 lines of 400 characters, and no line of
// docs/architecture.md §9 or of docs/threat-model.md (the whole file,
// #584) passes 2,000 characters. The maintainability matrix of
// docs/architecture.md §6 has a row for every product package (internal/,
// not internal/tools/) over 1,000 source lines (#678), and every row that
// decides Simplify or Trim states one "cap is N source lines" its package
// stays under (#674); this is also the only check on tools/budget's own
// cap (#677). A source line is a code line: a line of a non-test .go file
// that holds a Go token, so blank lines and comments never count (v0.11
// review A1).
//
// The facts README.md states about creep match the code (#808): which
// presets are verified, the classes a scan looks for and those with a PoC
// template, the exit codes, and the number of test apps and languages. They
// are read from the packages, the embedded preset YAML and testdata/apps,
// so there is no second list to keep. `-wiki <directory>` checks the same
// facts, and each preset's command line, in the pages of a local wiki clone
// instead; pages that record a past version are skipped. It reads only
// the sentence and table forms in claims.go. A fact, or a preset's state,
// that no page gives in one of them is a problem; a reworded copy is not
// noticed while another page or line still gives it. Any other prose is not
// checked, the bench corpus and its baseline included.
//
// It lives apart from internal/tools/budget, which is over its size cap
// (architecture §6), and is the home for further doc-consistency rules: each
// is one more entry in checks. `make budget` runs it, and so does the
// always-run docs-only job in pr.yml, because a docs-only pull request skips
// the budget job (ADR 0018 amendment, 2026-12-04).
package main
