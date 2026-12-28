// Package releasescripts tests the release workflow's shell scripts that
// hold a secret: .github/scripts/package-repos.sh (ADR 0033, ADR 0040) and
// .github/scripts/package-token-preflight.sh (#413).
//
// The preflight runs before the release job and fails on a missing token, a
// token GitHub rejects (401), one that is not a GitHub App installation
// token (#429), or one without Contents write or Pull requests write,
// probed with a branch at the all-zero object and a pull request from main
// into main that GitHub refuses (422); a 201 is deleted or closed and fails,
// and a rate limit says so instead of blaming the token. The token never
// reaches argv or the output.
//
// The push script is the only code that writes with PACKAGE_REPOS_TOKEN, the
// App installation token that opens the pull request moving the in-repo
// Homebrew cask and Scoop manifest every brew and scoop user installs from,
// so its refusals are protections: no token or a prerelease opens nothing; a cask or
// manifest that is not byte for byte its canonical render from checksums.txt
// (v0.7 release pentest H1), so any pin checksums.txt does not list, any URL
// outside the tag's release and any hook, stops it before any call; a failed
// read of main other than a 404 stops it; it never moves a file to an older
// version; and it writes only a fresh branch and a pull request, never main.
// The tests run it under bash with a fake gh on PATH against a small dist/ in
// t.TempDir(), so they need no network, token or release, and run in make
// check and the required protections job. They skip on Windows, where the
// release workflow does not run; CI runs them on Linux. The package has no
// product code and the layers table (internal/tools/*) keeps it out of the
// binary.
//
// It also tests .github/scripts/wait-job.sh (#685, ADR 0044), which keeps
// the order of the release jobs one approval starts together: it passes only
// on a success of exactly one job by that name in the run, so the release
// never builds after a failed preflight and the App key is never read before
// package-verify succeeded.
//
// It also tests .github/scripts/release-checksums.sh (v0.11 release pentest
// P1), which takes checksums.txt from the published release for the job
// that reads the App key: it fails closed, leaving no file, unless the
// release reports immutable and the download's sha256 equals the asset
// digest GitHub reports, so the file is the one package-verify checked.
//
// It also tests the release train's three scripts (#775, ADR 0048):
// release-tag.sh creates one tag on the commit it is given or none,
// release-prep-pr.sh opens a pull request that changes README.md alone, and
// release-verify.sh runs the documented verification commands on the
// published release candidate.
//
// It also holds .goreleaser.yaml to shipping NOTICE and THIRD_PARTY_NOTICES,
// with the commit's mtime, in every release archive beside LICENSE: the
// binary embeds the MIT-licensed gitleaks rules (#636) and links Go code
// whose licenses internal/tools/notices collects (#639), and their notices
// must travel with each copy. .github/scripts/archive-files.sh checks the
// same on goreleaser's real output in release.yml's dry-run: each archive
// must hold NOTICE, THIRD_PARTY_NOTICES and LICENSE at its root, and an
// unreadable archive or an empty dist/ fails.
//
// It also tests website/tapes/notice-check.sh (#736), which make gifs runs
// on the creep the tapes record before any tape: it fails on the staleness
// notice (#730), so a GIF re-recorded at release prep, from a commit past
// the last tag, never shows it; the tests run it on fakes and on creep built
// with the stamps make gifs gives it.
package releasescripts
