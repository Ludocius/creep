package sigstore

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Ludocius/creep/internal/gateway/sigstore/sigstoretest"
)

const testSAN = "https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/v9.9.9"

const testEnvironment = "release"

var goodLeaf = sigstoretest.Leaf{SAN: testSAN, Issuer: sigstoretest.Issuer, Environment: testEnvironment}

// mutate decodes a forged bundle, changes it and encodes it again.
func mutate(t *testing.T, bundle []byte, change func(*bundleJSON)) []byte {
	t.Helper()
	var b bundleJSON
	if err := json.Unmarshal(bundle, &b); err != nil {
		t.Fatal(err)
	}
	change(&b)
	out, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func entry(b *bundleJSON) *tlogEntryJSON { return &b.VerificationMaterial.TlogEntries[0] }

// TestVerifyRefuses forges a valid release signature and breaks one part
// at a time: each must fail closed with the error that names it (ADR 0047
// part 2, threat model U1).
func TestVerifyRefuses(t *testing.T) {
	f := sigstoretest.New(t)
	other := sigstoretest.New(t)
	root, err := ParseTrustedRoot(f.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	artifact := []byte("abc  creep_9.9.9_linux_amd64.tar.gz\n")
	good := f.Sign(t, artifact, goodLeaf, sigstoretest.Tree{Index: 5, Size: 11})
	otherSig := f.Sign(t, []byte("another file"), goodLeaf, sigstoretest.Tree{})
	id := Identity{SAN: testSAN, Issuer: sigstoretest.Issuer, Environment: testEnvironment}
	signed := func(leaf sigstoretest.Leaf) []byte { return f.Sign(t, artifact, leaf, sigstoretest.Tree{}) }
	environment := func(name string) []byte {
		return signed(sigstoretest.Leaf{SAN: testSAN, Issuer: sigstoretest.Issuer, Environment: name})
	}
	rawEnvironment := func(der []byte) []byte {
		return signed(sigstoretest.Leaf{SAN: testSAN, Issuer: sigstoretest.Issuer, RawEnvironment: der})
	}
	tests := []struct {
		name   string
		bundle []byte
		id     Identity
		want   error
	}{
		{"valid, deep in the tree", good, id, nil},
		{"valid, last leaf of an odd tree", f.Sign(t, artifact, goodLeaf, sigstoretest.Tree{Index: 10, Size: 11}), id, nil},
		{"valid, only leaf", f.Sign(t, artifact, goodLeaf, sigstoretest.Tree{}), id, nil},
		{"missing bundle", nil, id, ErrBundle},
		{"not JSON", []byte("<html>"), id, ErrBundle},
		{"other media type", mutate(t, good, func(b *bundleJSON) { b.MediaType = "application/vnd.dev.sigstore.bundle+json;version=0.1" }), id, ErrBundle},
		{"DSSE envelope", mutate(t, good, func(b *bundleJSON) { b.DsseEnvelope = json.RawMessage(`{}`) }), id, ErrBundle},
		{"no signature", mutate(t, good, func(b *bundleJSON) { b.MessageSignature = nil }), id, ErrBundle},
		{"no certificate", mutate(t, good, func(b *bundleJSON) { b.VerificationMaterial.Certificate = nil }), id, ErrBundle},
		{"no log entry", mutate(t, good, func(b *bundleJSON) { b.VerificationMaterial.TlogEntries = nil }), id, ErrBundle},
		{"two log entries", mutate(t, good, func(b *bundleJSON) {
			b.VerificationMaterial.TlogEntries = append(b.VerificationMaterial.TlogEntries, *entry(b))
		}), id, ErrBundle},
		{"other digest algorithm", mutate(t, good, func(b *bundleJSON) { b.MessageSignature.MessageDigest.Algorithm = "SHA2_384" }), id, ErrBundle},
		{"claims another digest", mutate(t, good, func(b *bundleJSON) { b.MessageSignature.MessageDigest.Digest[0] ^= 1 }), id, ErrSignature},
		{"signature over another file", mutate(t, good, func(b *bundleJSON) {
			var o bundleJSON
			_ = json.Unmarshal(otherSig, &o)
			b.MessageSignature.Signature = o.MessageSignature.Signature
		}), id, ErrSignature},
		{"Rekor v2 entry", mutate(t, good, func(b *bundleJSON) { entry(b).KindVersion.Version = "0.0.2" }), id, ErrBundle},
		{"unknown log", mutate(t, good, func(b *bundleJSON) { entry(b).LogID.KeyID = other.LogID() }), id, ErrSignature},
		{"no signed entry timestamp", mutate(t, good, func(b *bundleJSON) { entry(b).InclusionPromise = nil }), id, ErrSignature},
		{"moved integrated time", mutate(t, good, func(b *bundleJSON) { entry(b).IntegratedTime++ }), id, ErrSignature},
		{"integrated before the log key", mutate(t, good, func(b *bundleJSON) { entry(b).IntegratedTime = 1 }), id, ErrSignature},
		{"no inclusion proof", mutate(t, good, func(b *bundleJSON) { entry(b).InclusionProof = nil }), id, ErrSignature},
		{"tampered proof hash", mutate(t, good, func(b *bundleJSON) { entry(b).InclusionProof.Hashes[0][0] ^= 1 }), id, ErrSignature},
		{"short proof", mutate(t, good, func(b *bundleJSON) { p := entry(b).InclusionProof; p.Hashes = p.Hashes[1:] }), id, ErrSignature},
		{"index past the tree", mutate(t, good, func(b *bundleJSON) { entry(b).InclusionProof.LogIndex = 11 }), id, ErrSignature},
		{"other root hash", mutate(t, good, func(b *bundleJSON) { entry(b).InclusionProof.RootHash[0] ^= 1 }), id, ErrSignature},
		{"unsigned checkpoint", mutate(t, good, func(b *bundleJSON) {
			p := entry(b).InclusionProof
			p.Checkpoint.Envelope = p.Checkpoint.Envelope[:len(p.Checkpoint.Envelope)-20] + "AAAAAAAAAAAAAAAAAAA\n"
		}), id, ErrSignature},
		{"checkpoint without signatures", mutate(t, good, func(b *bundleJSON) { entry(b).InclusionProof.Checkpoint.Envelope = "rekor\n11\nx\n" }), id, ErrSignature},
		{"certificate from an untrusted CA", f.Sign(t, artifact, sigstoretest.Leaf{SAN: testSAN, Issuer: sigstoretest.Issuer, Environment: testEnvironment, SignedBy: other}, sigstoretest.Tree{}), id, ErrSignature},
		{"certificate expired when logged", f.Sign(t, artifact, sigstoretest.Leaf{SAN: testSAN, Issuer: sigstoretest.Issuer, Environment: testEnvironment, Expired: true}, sigstoretest.Tree{}), id, ErrSignature},
		{"swapped certificate", mutate(t, good, func(b *bundleJSON) {
			var o bundleJSON
			_ = json.Unmarshal(otherSig, &o)
			b.VerificationMaterial.Certificate = o.VerificationMaterial.Certificate
		}), id, ErrSignature},
		{"wrong signer", f.Sign(t, artifact, sigstoretest.Leaf{SAN: "https://github.com/evil/creep/.github/workflows/release.yml@refs/tags/v9.9.9", Issuer: sigstoretest.Issuer, Environment: testEnvironment}, sigstoretest.Tree{}), id, ErrIdentity},
		{"wrong tag", good, Identity{SAN: "https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/v9.9.8", Issuer: sigstoretest.Issuer, Environment: testEnvironment}, ErrIdentity},
		{"wrong issuer", f.Sign(t, artifact, sigstoretest.Leaf{SAN: testSAN, Issuer: "https://accounts.google.com", Environment: testEnvironment}, sigstoretest.Tree{}), id, ErrIdentity},
		{"no issuer", f.Sign(t, artifact, sigstoretest.Leaf{SAN: testSAN, Environment: testEnvironment}, sigstoretest.Tree{}), id, ErrIdentity},
		{"no environment", f.Sign(t, artifact, sigstoretest.Leaf{SAN: testSAN, Issuer: sigstoretest.Issuer}, sigstoretest.Tree{}), id, ErrIdentity},
		{"another environment", environment("release-tag"), id, ErrIdentity},
		{"environment differing only in case", environment("Release"), id, ErrIdentity},
		{"environment with a trailing NUL", environment("release\x00"), id, ErrIdentity},
		{"environment not DER", rawEnvironment([]byte("release")), id, ErrIdentity},
		{"environment empty", rawEnvironment([]byte{}), id, ErrIdentity},
		{"environment an empty string", rawEnvironment([]byte{0x0c, 0}), id, ErrIdentity},
		{"environment with trailing bytes", rawEnvironment(append([]byte{0x0c, 7}, "release!"...)), id, ErrIdentity},
		{"environment cut short", rawEnvironment(append([]byte{0x0c, 7}, "releas"...)), id, ErrIdentity},
		{"environment not a string", rawEnvironment(append([]byte{0x04, 7}, "release"...)), id, ErrIdentity},
		{"no environment asked", good, Identity{SAN: testSAN, Issuer: sigstoretest.Issuer}, ErrSignature},
		{"a second SAN", f.Sign(t, artifact, sigstoretest.Leaf{SAN: testSAN, Issuer: sigstoretest.Issuer, Environment: testEnvironment, ExtraDNS: "evil.example"}, sigstoretest.Tree{}), id, ErrIdentity},
		{"no identity asked", good, Identity{}, ErrSignature},
		{"SAN differing only in scheme case", f.Sign(t, artifact, sigstoretest.Leaf{RawSAN: "HTTPS://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/v9.9.9", Issuer: sigstoretest.Issuer, Environment: testEnvironment}, sigstoretest.Tree{}), id, ErrIdentity},
		{"SAN with a trailing slash", f.Sign(t, artifact, sigstoretest.Leaf{RawSAN: testSAN + "/", Issuer: sigstoretest.Issuer, Environment: testEnvironment}, sigstoretest.Tree{}), id, ErrIdentity},
		{"raw SAN equal to the identity", f.Sign(t, artifact, sigstoretest.Leaf{RawSAN: testSAN, Issuer: sigstoretest.Issuer, Environment: testEnvironment}, sigstoretest.Tree{}), id, nil},
		{"no SAN", f.Sign(t, artifact, sigstoretest.Leaf{Issuer: sigstoretest.Issuer, Environment: testEnvironment}, sigstoretest.Tree{}), id, ErrIdentity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Verify(root, tt.bundle, artifact, tt.id)
			if tt.want == nil && err != nil {
				t.Fatalf("Verify: %v", err)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("Verify = %v, want %v", err, tt.want)
			}
		})
	}
}

// TestParseTrustedRootRefuses covers roots Verify must never trust.
func TestParseTrustedRootRefuses(t *testing.T) {
	f := sigstoretest.New(t)
	good := f.Root(t)
	change := func(edit func(map[string]any)) []byte {
		var m map[string]any
		if err := json.Unmarshal(good, &m); err != nil {
			t.Fatal(err)
		}
		edit(m)
		b, _ := json.Marshal(m)
		return b
	}
	tests := []struct {
		name string
		root []byte
	}{
		{"not JSON", []byte("{")},
		{"other media type", change(func(m map[string]any) { m["mediaType"] = "x" })},
		{"no log", change(func(m map[string]any) { m["tlogs"] = []any{} })},
		{"no CA", change(func(m map[string]any) { m["certificateAuthorities"] = []any{} })},
		{"log ID not the key digest", change(func(m map[string]any) {
			m["tlogs"].([]any)[0].(map[string]any)["logId"] = map[string]any{"keyId": "AAAA"}
		})},
		{"only an Ed25519 log", change(func(m map[string]any) {
			m["tlogs"].([]any)[0].(map[string]any)["publicKey"].(map[string]any)["keyDetails"] = "PKIX_ED25519"
		})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := ParseTrustedRoot(tt.root); !errors.Is(err, ErrRoot) {
				t.Fatalf("ParseTrustedRoot = %v, want ErrRoot", err)
			}
		})
	}
	if _, err := ParseTrustedRoot(good); err != nil {
		t.Fatalf("forged root: %v", err)
	}
}
