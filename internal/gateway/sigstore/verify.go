package sigstore

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"time"
)

var (
	// ErrBundle means the bundle is malformed or of a kind Verify does not
	// check in full.
	ErrBundle = errors.New("sigstore: unsupported or malformed bundle")
	// ErrSignature means a signature, proof or certificate did not verify.
	ErrSignature = errors.New("sigstore: verification failed")
	// ErrIdentity means the certificate names another signer or issuer.
	ErrIdentity = errors.New("sigstore: signer identity mismatch")
)

// Fulcio's OIDC issuer extensions: .1.8 holds a DER UTF8String, the
// deprecated .1.1 the raw string.
var (
	oidIssuerV2 = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 8}
	oidIssuerV1 = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 1}
)

// Identity is the signer a bundle must name: the certificate's SAN URI
// (the workflow file at a ref) and the OIDC issuer that vouched for it.
type Identity struct {
	SAN    string
	Issuer string
}

// Verify proves that artifact was signed by want, as the package doc
// lists, using only root and the bundle. Any error means not verified.
func Verify(root *TrustedRoot, bundle, artifact []byte, want Identity) error {
	if root == nil || want.SAN == "" || want.Issuer == "" {
		return fmt.Errorf("%w: no trusted root or identity", ErrSignature)
	}
	b, err := parseBundle(bundle)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(artifact)
	if len(b.digest) > 0 && !bytes.Equal(b.digest, digest[:]) {
		return fmt.Errorf("%w: the bundle signs another file", ErrSignature)
	}
	leaf, err := x509.ParseCertificate(b.cert)
	if err != nil {
		return fmt.Errorf("%w: certificate: %w", ErrBundle, err)
	}
	integrated, err := verifyEntry(root, b.entry)
	if err != nil {
		return err
	}
	if err := checkBody(b, leaf, digest[:]); err != nil {
		return err
	}
	if err := verifyChain(root, leaf, integrated); err != nil {
		return err
	}
	if err := checkIdentity(leaf, want); err != nil {
		return err
	}
	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok || !ecdsa.VerifyASN1(pub, digest[:], b.signature) {
		return fmt.Errorf("%w: signature does not verify", ErrSignature)
	}
	return nil
}

type hashedRekord struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Spec       struct {
		Data struct {
			Hash struct {
				Algorithm string `json:"algorithm"`
				Value     string `json:"value"`
			} `json:"hash"`
		} `json:"data"`
		Signature struct {
			Content   []byte `json:"content"`
			PublicKey struct {
				Content []byte `json:"content"`
			} `json:"publicKey"`
		} `json:"signature"`
	} `json:"spec"`
}

// checkBody ties the logged entry to this bundle: the same digest,
// signature and certificate, so a valid entry for another file or signer
// cannot vouch for this one.
func checkBody(b parsedBundle, leaf *x509.Certificate, digest []byte) error {
	var body hashedRekord
	if err := json.Unmarshal(b.entry.CanonicalizedBody, &body); err != nil {
		return fmt.Errorf("%w: entry body: %w", ErrBundle, err)
	}
	if body.Kind != "hashedrekord" || body.APIVersion != "0.0.1" || body.Spec.Data.Hash.Algorithm != "sha256" {
		return fmt.Errorf("%w: entry body kind %q %q", ErrBundle, body.Kind, body.APIVersion)
	}
	if body.Spec.Data.Hash.Value != hex.EncodeToString(digest) {
		return fmt.Errorf("%w: the log entry is for another file", ErrSignature)
	}
	if !bytes.Equal(body.Spec.Signature.Content, b.signature) {
		return fmt.Errorf("%w: the log entry holds another signature", ErrSignature)
	}
	block, _ := pem.Decode(body.Spec.Signature.PublicKey.Content)
	if block == nil || !bytes.Equal(block.Bytes, leaf.Raw) {
		return fmt.Errorf("%w: the log entry holds another certificate", ErrSignature)
	}
	return nil
}

// verifyChain accepts the leaf when one CA of the root, valid at the
// integrated time, issued it for code signing at that time.
func verifyChain(root *TrustedRoot, leaf *x509.Certificate, at time.Time) error {
	var errs []error
	for _, ca := range root.cas {
		if !ca.window.contains(at) {
			continue
		}
		roots, inter := x509.NewCertPool(), x509.NewCertPool()
		roots.AddCert(ca.root)
		for _, c := range ca.intermediates {
			inter.AddCert(c)
		}
		_, err := leaf.Verify(x509.VerifyOptions{
			Roots: roots, Intermediates: inter, CurrentTime: at,
			KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
		})
		if err == nil {
			return nil
		}
		errs = append(errs, err)
	}
	return fmt.Errorf("%w: certificate does not chain to the trusted root at %s: %w", ErrSignature, at, errors.Join(errs...))
}

// checkIdentity wants exactly one SAN, the wanted URI, and the wanted
// issuer.
func checkIdentity(leaf *x509.Certificate, want Identity) error {
	others := len(leaf.DNSNames) + len(leaf.EmailAddresses) + len(leaf.IPAddresses)
	if len(leaf.URIs) != 1 || others != 0 || leaf.URIs[0].String() != want.SAN {
		return fmt.Errorf("%w: certificate does not name %s", ErrIdentity, want.SAN)
	}
	issuer, err := certIssuer(leaf)
	if err != nil {
		return err
	}
	if issuer != want.Issuer {
		return fmt.Errorf("%w: issuer %q, want %q", ErrIdentity, issuer, want.Issuer)
	}
	return nil
}

func certIssuer(leaf *x509.Certificate) (string, error) {
	for _, ext := range leaf.Extensions {
		if ext.Id.Equal(oidIssuerV2) {
			var s string
			if rest, err := asn1.Unmarshal(ext.Value, &s); err != nil || len(rest) != 0 {
				return "", fmt.Errorf("%w: malformed issuer extension", ErrIdentity)
			}
			return s, nil
		}
	}
	for _, ext := range leaf.Extensions {
		if ext.Id.Equal(oidIssuerV1) {
			return string(ext.Value), nil
		}
	}
	return "", fmt.Errorf("%w: certificate names no issuer", ErrIdentity)
}
