// Package ciscripts tests the CI and repository-settings shell scripts that
// guard the repository itself: .github/scripts/secrets-scan.sh (#513) and
// .github/scripts/settings-drift.sh (#50, #499).
//
// The secrets scan runs in the required secrets check, so its range is a
// protection: a pull request scans only its own commits, so a flagged commit
// on another fetched branch cannot fail it, while a secret the pull request
// adds still does; a push scans the pushed commit's history; and an empty,
// malformed or unknown SHA, or an unknown event, fails the check before
// gitleaks runs (a head already in the base still scans no commits). The
// weekly run (schedule or workflow_dispatch, #524) scans every fetched ref,
// and every mode diffs a merge against git's automatic merge of its parents
// (--remerge-diff), so a secret added only in a merge's resolution is
// scanned while a pull request that merges main never reports main's
// commits as its own.
// The secrets job in ci.yml is pinned too: it runs the script once, with
// the SHAs from the event, on a full-history checkout without stored
// credentials and a read-only token, and runs gitleaks nowhere else; the
// weekly secrets job in weekly.yml is pinned the same way, to ci.yml's
// gitleaks release and install step and to the default branch, and its
// report job (#531), the only one with a write permission (issues only),
// turns a failed scheduled run into one public tracking issue that holds
// the run link and job results but never a log, finding or crasher;
// live-verify.yml's report job (#537) is pinned the same way, and both reuse
// only an issue the workflow opened with exactly its title. The drift
// check must report an environment that is not on GitHub yet, or
// whose deployment branch policy is null, as drift, which make rulesets
// applies, and still fail on any other failed read. The tests run each
// script under bash in t.TempDir() with a fake gitleaks (on a real git
// repository) or fake gh and go on PATH, so they need no network, token or
// gitleaks. They skip on Windows, where the scripts do not run; CI runs them
// on Linux. .github/scripts/test-shard.sh, which splits make check's go
// test run into the two shards each OS's required test jobs run (#512), is
// tested against the real go list ./... and the internal/cli,
// internal/sandbox, internal/redact and internal/calibrate tests it splits
// by name: the shards together run every package and every one of those
// tests exactly once, with make check's flags, each shard runs one sandbox
// part, and a stale package list, a failed go list, a failed go test call or
// a package time over 60 % of the -timeout (#607) fails the shard.
// .github/scripts/tester-digest.sh, weekly.yml's tester-digest job (#582),
// is tested with a fake docker and sleep: it passes when the registry's
// index digest for golang:<go.mod toolchain> is the one tester.md pins,
// notes a republish of the same Go or a registry that keeps answering 429,
// 5xx or timing out after bounded retries (#598), and fails on a pin at
// another Go, a not-found answer or a malformed one.
// .github/scripts/bench-speed.sh, which decides whether the nightly bench
// calibrates (#786), is tested with a fake curl: only a runner measured too
// slow skips it, with a warning, and one it cannot measure fails.
// .github/scripts/bench-cpu.sh, which leaves Ollama one CPU library so the
// nightly's answers do not follow the runner (#803), is tested with a fake
// docker: another library, before or after the model loads, fails. Every workflow's
// setup-go step sets cache: false, every golangci-lint-action step
// skip-cache: true, and none uses actions/cache, so no
// required check links object code a job on main could have saved in
// main's cache scope (v0.10.0 release pentest P2). The package has
// no product code and the layers table (internal/tools/*) keeps it out of
// the binary.
package ciscripts
