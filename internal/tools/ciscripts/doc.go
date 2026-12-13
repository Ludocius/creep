// Package ciscripts tests the CI and repository-settings shell scripts that
// guard the repository itself: .github/scripts/secrets-scan.sh (#513) and
// .github/scripts/settings-drift.sh (#50, #499).
//
// The secrets scan runs in the required secrets check, so its range is a
// protection: a pull request scans only its own commits, so a flagged commit
// on another fetched branch cannot fail it, while a secret the pull request
// adds still does; a push scans the pushed commit's history; and an empty,
// malformed or unknown SHA, or an unknown event, fails the check instead of
// scanning an empty range. The drift check must report a fresh environment
// whose deployment branch policy is null as drift, which make rulesets
// applies, and still fail on any other failed read. The tests run each
// script under bash in t.TempDir() with a fake gitleaks (on a real git
// repository) or fake gh and go on PATH, so they need no network, token or
// gitleaks. They skip on Windows, where the scripts do not run; CI runs them
// on Linux. The package has no product code and the layers table
// (internal/tools/*) keeps it out of the binary.
package ciscripts
