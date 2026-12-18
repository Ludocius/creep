package sigstore

import (
	"encoding/json"
	"fmt"
)

// bundleMediaType is the only bundle format Verify reads: what cosign v3
// writes with --bundle.
const bundleMediaType = "application/vnd.dev.sigstore.bundle.v0.3+json"

type bundleJSON struct {
	MediaType            string               `json:"mediaType"`
	VerificationMaterial verificationMaterial `json:"verificationMaterial"`
	MessageSignature     *messageSignature    `json:"messageSignature,omitempty"`
	DsseEnvelope         json.RawMessage      `json:"dsseEnvelope,omitempty"`
}

type verificationMaterial struct {
	Certificate *rawBytes       `json:"certificate,omitempty"`
	TlogEntries []tlogEntryJSON `json:"tlogEntries"`
}

type rawBytes struct {
	RawBytes []byte `json:"rawBytes"`
}

type messageSignature struct {
	MessageDigest messageDigest `json:"messageDigest"`
	Signature     []byte        `json:"signature"`
}

type messageDigest struct {
	Algorithm string `json:"algorithm"`
	Digest    []byte `json:"digest"`
}

type tlogEntryJSON struct {
	LogIndex          int64               `json:"logIndex,string"`
	LogID             logID               `json:"logId"`
	KindVersion       kindVersion         `json:"kindVersion"`
	IntegratedTime    int64               `json:"integratedTime,string"`
	InclusionPromise  *inclusionPromise   `json:"inclusionPromise,omitempty"`
	InclusionProof    *inclusionProofJSON `json:"inclusionProof,omitempty"`
	CanonicalizedBody []byte              `json:"canonicalizedBody"`
}

type logID struct {
	KeyID []byte `json:"keyId"`
}

type kindVersion struct {
	Kind    string `json:"kind"`
	Version string `json:"version"`
}

type inclusionPromise struct {
	SignedEntryTimestamp []byte `json:"signedEntryTimestamp"`
}

type inclusionProofJSON struct {
	LogIndex   int64      `json:"logIndex,string"`
	RootHash   []byte     `json:"rootHash"`
	TreeSize   int64      `json:"treeSize,string"`
	Hashes     [][]byte   `json:"hashes"`
	Checkpoint checkpoint `json:"checkpoint"`
}

type checkpoint struct {
	Envelope string `json:"envelope"`
}

// parsedBundle is a bundle with every part Verify needs present.
type parsedBundle struct {
	cert      []byte
	digest    []byte // the message digest the bundle claims, may be empty
	signature []byte
	entry     tlogEntryJSON
}

// parseBundle refuses any bundle shape Verify does not check in full.
func parseBundle(data []byte) (parsedBundle, error) {
	var b bundleJSON
	if err := json.Unmarshal(data, &b); err != nil {
		return parsedBundle{}, fmt.Errorf("%w: %w", ErrBundle, err)
	}
	if b.MediaType != bundleMediaType {
		return parsedBundle{}, fmt.Errorf("%w: media type %q, want %q", ErrBundle, b.MediaType, bundleMediaType)
	}
	if len(b.DsseEnvelope) > 0 || b.MessageSignature == nil || len(b.MessageSignature.Signature) == 0 {
		return parsedBundle{}, fmt.Errorf("%w: want a message signature", ErrBundle)
	}
	if b.VerificationMaterial.Certificate == nil || len(b.VerificationMaterial.Certificate.RawBytes) == 0 {
		return parsedBundle{}, fmt.Errorf("%w: no signing certificate", ErrBundle)
	}
	if len(b.VerificationMaterial.TlogEntries) != 1 {
		return parsedBundle{}, fmt.Errorf("%w: want exactly one transparency log entry, got %d", ErrBundle, len(b.VerificationMaterial.TlogEntries))
	}
	md := b.MessageSignature.MessageDigest
	if len(md.Digest) > 0 && md.Algorithm != "SHA2_256" {
		return parsedBundle{}, fmt.Errorf("%w: digest algorithm %q", ErrBundle, md.Algorithm)
	}
	return parsedBundle{
		cert:      b.VerificationMaterial.Certificate.RawBytes,
		digest:    md.Digest,
		signature: b.MessageSignature.Signature,
		entry:     b.VerificationMaterial.TlogEntries[0],
	}, nil
}
