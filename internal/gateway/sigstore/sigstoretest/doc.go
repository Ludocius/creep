// Package sigstoretest forges Sigstore trusted roots and bundles for tests, with keys made in the test.
//
// A test of creep update (ADR 0047) needs releases signed the way the
// release workflow signs them, by a signer it controls: a Fulcio-like CA,
// a short-lived leaf with the workflow identity, and a Rekor-like log with
// a signed entry timestamp, an inclusion proof and a signed checkpoint.
// Nothing here is trusted by the binary: only tests import it.
package sigstoretest
