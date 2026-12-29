// Package sigstore verifies a Sigstore bundle offline, against a trusted root pinned in the binary, with the standard library only.
//
// creep update (ADR 0047) replaces the running binary only after the
// release's checksums.txt is proven to be signed by the release workflow.
// The release signs it with cosign's keyless flow: a short-lived Fulcio
// certificate names the workflow, and the signature is entered in the
// Rekor transparency log. The bundle (checksums.txt.sigstore.json) carries
// the certificate, the signature, the log entry, its signed entry
// timestamp and its inclusion proof with a signed checkpoint, so every
// check runs here with no network call: no TUF, Rekor or Fulcio request.
//
// Verify checks, and fails closed on anything it does not recognize:
//   - the bundle is a v0.3 bundle with a message signature (no DSSE), one
//     hashedrekord 0.0.1 entry from a Rekor log of the trusted root, its
//     signed entry timestamp and its inclusion proof;
//   - the signed entry timestamp over the entry, by the log's key;
//   - the inclusion proof (RFC 6962 hashes) up to the checkpoint's root,
//     and the checkpoint's signature by the same log key;
//   - the entry's body names the artifact's SHA-256, the bundle's
//     signature and the bundle's certificate;
//   - the certificate chains to a Fulcio CA of the trusted root for code
//     signing at the log's integrated time, inside the CA's and the log
//     key's validity windows;
//   - the certificate's only SAN is the wanted identity, and its OIDC issuer
//     and deployment environment extensions the wanted ones;
//   - the ECDSA signature over the artifact's SHA-256 by the certificate.
//
// Not checked: the certificate's embedded SCTs (the Rekor inclusion proof
// is the transparency evidence creep relies on) and RFC 3161 timestamps
// (the integrated time comes from the signed entry timestamp). Rekor v2
// entries (hashedrekord 0.0.2, Ed25519 checkpoints) are refused, not
// skipped: a release signed that way fails closed until this package
// supports it.
//
// It lives under internal/gateway, though it opens nothing, because
// crypto/x509 imports package net. `make budget` holds it to every network
// rule (AGENTS.md invariant 1) and lets it reach net through crypto/x509
// only (netExceptions, #746); its only inputs are bytes the caller already
// holds.
//
// The trusted root (trusted_root.json) is the Sigstore public-good root,
// written by `gh attestation trusted-root` from the TUF repository; a
// creep release refreshes it, nothing fetches it at run time.
package sigstore
