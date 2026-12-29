// Package selfupdate replaces the running creep binary with the latest release, only after the release's signature, digest and version all check out (ADR 0047).
//
// It decides and verifies; it opens nothing itself. Every download goes
// through Deps.Fetch, which production wires to the gateway's release
// client (the fixed GitHub release hosts, egress.log), and the new
// binary's version check through Deps.Probe, the gateway's ProbeRelease.
// Run fails closed: any error replaces nothing, and the binary is replaced
// only when, in order,
//   - the real path of the binary (os.Executable through every link) was
//     not installed by Homebrew, Scoop or go install, which keep their own
//     records and get their own command instead;
//   - the running build is a release tag (or --from-untagged was given),
//     and the latest release's tag is strictly newer, vMAJOR.MINOR.PATCH,
//     neither a draft nor a prerelease;
//   - the binary, its directory and the directories above it pass
//     Deps.CheckTarget (threat model U3);
//   - checksums.txt verifies against its Sigstore bundle offline, signed
//     by the release workflow at that tag in the release environment
//     (sigstore.Verify), every name it lists belongs to that version, and the archive's SHA-256 is the one
//     it lists;
//   - the archive holds exactly one creep binary at its root, which is
//     written to a new temporary file beside the old one and reports the
//     same tag when run with version.
//
// The old binary is kept as <name>.bak; on Windows, where a running .exe
// cannot be overwritten but can be renamed, the same two renames work, and
// a failure of the second puts the old binary back.
package selfupdate
