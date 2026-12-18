// Command releaseverify verifies a release's checksums.txt and its
// Sigstore bundle the way creep update does: offline, with
// internal/gateway/sigstore against the root pinned in the binary, for the
// identity selfupdate.Signer gives the tag (ADR 0047, auditor A1), and
// with selfupdate.Checksums, the rule that every name it lists is an asset
// of that tag (#745).
//
// The release workflow runs it before the draft is published and again in
// package-verify on the published files, beside cosign: a bundle cosign
// accepts but creep refuses (a Rekor v2 or DSSE bundle, say) would ship a
// release no creep update can install, so it fails the release instead.
//
// It reads two local files and makes no network call. It is stdlib-only
// build tooling; the layers table (internal/tools/*) keeps it out of the
// binary.
package main
