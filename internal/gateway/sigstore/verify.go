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

// Fulcio's extensions: the OIDC issuer, a DER string in .1.8 and the raw
// string in the deprecated .1.1, and the deployment environment of the job
// that signed, a DER string.
var (
	oidIssuerV2    = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 8}
	oidIssuerV1    = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 1}
	oidEnvironment = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 23}
)

// Identity is the signer a bundle must name: the certificate's SAN URI
// (the workflow file at a ref), the OIDC issuer that vouched for it and the
// deployment environment its job ran in.
type Identity struct {
	SAN         string
	Issuer      string
	Environment string
}

// Verify proves that artifact was signed by want, as the package doc
// lists, using only root and the bundle. Any error means not verified.
func Verify(root *TrustedRoot, bundle, artifact []byte, want Identity) error {
	if root == nil || want.SAN == "" || want.Issuer == "" || want.Environment == "" {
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

// checkIdentity wants exactly one SAN, a URI whose bytes are the wanted
// identity (compared raw, with no URL parsing or normalization), and the
// wanted issuer and deployment environment.
func checkIdentity(leaf *x509.Certificate, want Identity) error {
	sans, err := subjectAltNames(leaf)
	if err != nil {
		return err
	}
	if len(sans) != 1 || sans[0].Class != asn1.ClassContextSpecific || sans[0].Tag != sanURITag || string(sans[0].Bytes) != want.SAN {
		return fmt.Errorf("%w: certificate does not name %s", ErrIdentity, want.SAN)
	}
	issuer, err := certIssuer(leaf)
	if err != nil {
		return err
	}
	if issuer != want.Issuer {
		return fmt.Errorf("%w: issuer %q, want %q", ErrIdentity, issuer, want.Issuer)
	}
	environment, ok, err := stringExtension(leaf, oidEnvironment)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: certificate names no deployment environment, want %q", ErrIdentity, want.Environment)
	}
	if environment != want.Environment {
		return fmt.Errorf("%w: deployment environment %q, want %q", ErrIdentity, environment, want.Environment)
	}
	return nil
}

// sanURITag is the GeneralName tag of a uniformResourceIdentifier.
const sanURITag = 6

var oidSubjectAltName = asn1.ObjectIdentifier{2, 5, 29, 17}

// subjectAltNames returns the raw GeneralNames of the leaf's SAN extension.
func subjectAltNames(leaf *x509.Certificate) ([]asn1.RawValue, error) {
	for _, ext := range leaf.Extensions {
		if !ext.Id.Equal(oidSubjectAltName) {
			continue
		}
		var seq asn1.RawValue
		rest, err := asn1.Unmarshal(ext.Value, &seq)
		if err != nil || len(rest) != 0 || seq.Tag != asn1.TagSequence {
			return nil, fmt.Errorf("%w: malformed SAN extension", ErrIdentity)
		}
		var names []asn1.RawValue
		for b := seq.Bytes; len(b) > 0; {
			var name asn1.RawValue
			if b, err = asn1.Unmarshal(b, &name); err != nil {
				return nil, fmt.Errorf("%w: malformed SAN extension", ErrIdentity)
			}
			names = append(names, name)
		}
		return names, nil
	}
	return nil, fmt.Errorf("%w: certificate has no SAN", ErrIdentity)
}

func certIssuer(leaf *x509.Certificate) (string, error) {
	if issuer, ok, err := stringExtension(leaf, oidIssuerV2); ok || err != nil {
		return issuer, err
	}
	for _, ext := range leaf.Extensions {
		if ext.Id.Equal(oidIssuerV1) {
			return string(ext.Value), nil
		}
	}
	return "", fmt.Errorf("%w: certificate names no issuer", ErrIdentity)
}

// stringExtension decodes the DER string in the leaf's extension id, and
// reports whether the leaf has one.
func stringExtension(leaf *x509.Certificate, id asn1.ObjectIdentifier) (string, bool, error) {
	for _, ext := range leaf.Extensions {
		if !ext.Id.Equal(id) {
			continue
		}
		var s string
		if rest, err := asn1.Unmarshal(ext.Value, &s); err != nil || len(rest) != 0 {
			return "", false, fmt.Errorf("%w: malformed extension %s", ErrIdentity, id)
		}
		return s, true, nil
	}
	return "", false, nil
}
