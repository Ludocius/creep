package sigstore

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

//go:embed trusted_root.json
var publicGoodRoot []byte

// ErrRoot means a trusted root could not be read or holds nothing usable.
var ErrRoot = errors.New("sigstore: unusable trusted root")

// rekorKeyDetails is the only log key type Verify accepts: Rekor v1's.
const rekorKeyDetails = "PKIX_ECDSA_P256_SHA_256"

// TrustedRoot holds the Fulcio CAs and Rekor log keys a bundle must chain to.
type TrustedRoot struct {
	cas   []certAuthority
	tlogs map[string]transparencyLog // by hex log ID
}

type certAuthority struct {
	root          *x509.Certificate
	intermediates []*x509.Certificate
	window        validity
}

type transparencyLog struct {
	key    *ecdsa.PublicKey
	id     []byte
	window validity
}

// validity is a key's or a CA's validFor; a zero End is open-ended.
type validity struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

func (v validity) contains(t time.Time) bool {
	if t.Before(v.Start) {
		return false
	}
	return v.End.IsZero() || !t.After(v.End)
}

type rootJSON struct {
	MediaType string `json:"mediaType"`
	Tlogs     []struct {
		PublicKey struct {
			RawBytes   []byte   `json:"rawBytes"`
			KeyDetails string   `json:"keyDetails"`
			ValidFor   validity `json:"validFor"`
		} `json:"publicKey"`
		LogID struct {
			KeyID []byte `json:"keyId"`
		} `json:"logId"`
	} `json:"tlogs"`
	CertificateAuthorities []struct {
		CertChain struct {
			Certificates []struct {
				RawBytes []byte `json:"rawBytes"`
			} `json:"certificates"`
		} `json:"certChain"`
		ValidFor validity `json:"validFor"`
	} `json:"certificateAuthorities"`
}

// PublicGood returns the Sigstore public-good trusted root pinned in creep.
func PublicGood() (*TrustedRoot, error) {
	return ParseTrustedRoot(publicGoodRoot)
}

// ParseTrustedRoot reads a trusted_root.json. Log keys other than ECDSA
// P-256 (Rekor v2's Ed25519) are left out, so their entries never verify.
func ParseTrustedRoot(data []byte) (*TrustedRoot, error) {
	var raw rootJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRoot, err)
	}
	if raw.MediaType != "application/vnd.dev.sigstore.trustedroot+json;version=0.1" {
		return nil, fmt.Errorf("%w: media type %q", ErrRoot, raw.MediaType)
	}
	r := &TrustedRoot{tlogs: map[string]transparencyLog{}}
	if err := r.addLogs(raw); err != nil {
		return nil, err
	}
	if err := r.addCAs(raw); err != nil {
		return nil, err
	}
	if len(r.cas) == 0 || len(r.tlogs) == 0 {
		return nil, fmt.Errorf("%w: no certificate authority or no ECDSA log key", ErrRoot)
	}
	return r, nil
}

func (r *TrustedRoot) addLogs(raw rootJSON) error {
	for _, t := range raw.Tlogs {
		if t.PublicKey.KeyDetails != rekorKeyDetails {
			continue
		}
		pub, err := x509.ParsePKIXPublicKey(t.PublicKey.RawBytes)
		if err != nil {
			return fmt.Errorf("%w: log key: %w", ErrRoot, err)
		}
		key, ok := pub.(*ecdsa.PublicKey)
		if !ok {
			return fmt.Errorf("%w: log key is not ECDSA", ErrRoot)
		}
		// The log ID is the SHA-256 of the key; a root that says otherwise
		// is corrupt.
		sum := sha256.Sum256(t.PublicKey.RawBytes)
		if !bytes.Equal(sum[:], t.LogID.KeyID) {
			return fmt.Errorf("%w: log ID is not the key's digest", ErrRoot)
		}
		r.tlogs[hex.EncodeToString(sum[:])] = transparencyLog{key: key, id: sum[:], window: t.PublicKey.ValidFor}
	}
	return nil
}

func (r *TrustedRoot) addCAs(raw rootJSON) error {
	for _, ca := range raw.CertificateAuthorities {
		chain := ca.CertChain.Certificates
		if len(chain) == 0 {
			return fmt.Errorf("%w: empty CA chain", ErrRoot)
		}
		certs := make([]*x509.Certificate, len(chain))
		for i, c := range chain {
			cert, err := x509.ParseCertificate(c.RawBytes)
			if err != nil {
				return fmt.Errorf("%w: CA certificate: %w", ErrRoot, err)
			}
			certs[i] = cert
		}
		// The chain runs from the issuing CA to the root.
		last := len(certs) - 1
		r.cas = append(r.cas, certAuthority{root: certs[last], intermediates: certs[:last], window: ca.ValidFor})
	}
	return nil
}
