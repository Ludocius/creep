package sigstoretest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/url"
	"testing"
	"time"
)

// Issuer is the OIDC issuer of GitHub Actions, which signs creep releases.
const Issuer = "https://token.actions.githubusercontent.com"

var (
	oidIssuer      = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 8}
	oidEnvironment = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 23}
)

// Forge holds a CA and a log key; Root and Sign use them.
type Forge struct {
	caKey  *ecdsa.PrivateKey
	caCert *x509.Certificate
	logKey *ecdsa.PrivateKey
	logDER []byte
	// Now is the integrated time of every entry Sign makes.
	Now time.Time
}

// New makes a fresh CA and log key.
func New(tb testing.TB) *Forge {
	tb.Helper()
	f := &Forge{caKey: newKey(tb), logKey: newKey(tb), Now: time.Unix(1797349690, 0).UTC()}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "forged sigstore"},
		NotBefore: f.Now.Add(-24 * time.Hour), NotAfter: f.Now.Add(365 * 24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &f.caKey.PublicKey, f.caKey)
	if err != nil {
		tb.Fatal(err)
	}
	if f.caCert, err = x509.ParseCertificate(der); err != nil {
		tb.Fatal(err)
	}
	if f.logDER, err = x509.MarshalPKIXPublicKey(&f.logKey.PublicKey); err != nil {
		tb.Fatal(err)
	}
	return f
}

func newKey(tb testing.TB) *ecdsa.PrivateKey {
	tb.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		tb.Fatal(err)
	}
	return k
}

// LogID is the SHA-256 of the log key, as Rekor names it.
func (f *Forge) LogID() []byte {
	sum := sha256.Sum256(f.logDER)
	return sum[:]
}

// Root returns a trusted_root.json holding the forge's CA and log key.
func (f *Forge) Root(tb testing.TB) []byte {
	tb.Helper()
	root := map[string]any{
		"mediaType": "application/vnd.dev.sigstore.trustedroot+json;version=0.1",
		"tlogs": []any{map[string]any{
			"baseUrl": "https://rekor.invalid", "hashAlgorithm": "SHA2_256",
			"publicKey": map[string]any{"rawBytes": f.logDER, "keyDetails": "PKIX_ECDSA_P256_SHA_256",
				"validFor": map[string]any{"start": f.Now.Add(-48 * time.Hour).Format(time.RFC3339)}},
			"logId": map[string]any{"keyId": f.LogID()},
		}},
		"certificateAuthorities": []any{map[string]any{
			"certChain": map[string]any{"certificates": []any{map[string]any{"rawBytes": f.caCert.Raw}}},
			"validFor":  map[string]any{"start": f.Now.Add(-48 * time.Hour).Format(time.RFC3339)},
		}},
	}
	b, err := json.Marshal(root)
	if err != nil {
		tb.Fatal(err)
	}
	return b
}

// Leaf shapes the signing certificate Sign makes.
type Leaf struct {
	SAN string // the URI SAN; "" leaves none
	// RawSAN writes the URI SAN bytes as given, unparsed (instead of SAN).
	RawSAN      string
	Issuer      string // the issuer extension; "" leaves none
	Environment string // the deployment environment extension; "" leaves none
	// RawEnvironment writes that extension's bytes as given (instead of
	// Environment).
	RawEnvironment []byte
	ExtraDNS       string // a second SAN, a DNS name
	Expired        bool   // the leaf expired before the integrated time
	// SignedBy is another forge whose CA issues the leaf (an untrusted CA).
	SignedBy *Forge
}

// Tree places the entry in a log of Size entries at Index.
type Tree struct{ Index, Size int64 }

// Sign returns a v0.3 bundle over artifact, as cosign sign-blob writes it.
func (f *Forge) Sign(tb testing.TB, artifact []byte, leaf Leaf, tree Tree) []byte {
	tb.Helper()
	key := newKey(tb)
	cert := f.leafCert(tb, key, leaf)
	digest := sha256.Sum256(artifact)
	sig, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	if err != nil {
		tb.Fatal(err)
	}
	body := rekorBody(tb, digest[:], sig, cert)
	entry := f.entry(tb, body, tree)
	b, err := json.Marshal(map[string]any{
		"mediaType": "application/vnd.dev.sigstore.bundle.v0.3+json",
		"verificationMaterial": map[string]any{
			"certificate": map[string]any{"rawBytes": cert},
			"tlogEntries": []any{entry},
		},
		"messageSignature": map[string]any{
			"messageDigest": map[string]any{"algorithm": "SHA2_256", "digest": digest[:]},
			"signature":     sig,
		},
	})
	if err != nil {
		tb.Fatal(err)
	}
	return b
}

func (f *Forge) leafCert(tb testing.TB, key *ecdsa.PrivateKey, leaf Leaf) []byte {
	tb.Helper()
	issuer := f
	if leaf.SignedBy != nil {
		issuer = leaf.SignedBy
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		NotBefore:    f.Now.Add(-time.Minute), NotAfter: f.Now.Add(9 * time.Minute),
		KeyUsage:    x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageCodeSigning},
	}
	if leaf.Expired {
		tmpl.NotBefore, tmpl.NotAfter = f.Now.Add(-20*time.Minute), f.Now.Add(-10*time.Minute)
	}
	if leaf.SAN != "" {
		u, err := url.Parse(leaf.SAN)
		if err != nil {
			tb.Fatal(err)
		}
		tmpl.URIs = []*url.URL{u}
	}
	if leaf.ExtraDNS != "" {
		tmpl.DNSNames = []string{leaf.ExtraDNS}
	}
	if leaf.RawSAN != "" {
		tmpl.ExtraExtensions = append(tmpl.ExtraExtensions, rawSANExtension(tb, leaf.RawSAN))
	}
	if leaf.Issuer != "" {
		tmpl.ExtraExtensions = append(tmpl.ExtraExtensions, pkix.Extension{Id: oidIssuer, Value: utf8String(tb, leaf.Issuer)})
	}
	if leaf.Environment != "" {
		tmpl.ExtraExtensions = append(tmpl.ExtraExtensions, pkix.Extension{Id: oidEnvironment, Value: utf8String(tb, leaf.Environment)})
	}
	if leaf.RawEnvironment != nil {
		tmpl.ExtraExtensions = append(tmpl.ExtraExtensions, pkix.Extension{Id: oidEnvironment, Value: leaf.RawEnvironment})
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, issuer.caCert, &key.PublicKey, issuer.caKey)
	if err != nil {
		tb.Fatal(err)
	}
	return der
}

// utf8String is s as the DER UTF8String Fulcio writes.
func utf8String(tb testing.TB, s string) []byte {
	tb.Helper()
	v, err := asn1.MarshalWithParams(s, "utf8")
	if err != nil {
		tb.Fatal(err)
	}
	return v
}

func rekorBody(tb testing.TB, digest, sig, cert []byte) []byte {
	tb.Helper()
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert})
	b, err := json.Marshal(map[string]any{
		"apiVersion": "0.0.1", "kind": "hashedrekord",
		"spec": map[string]any{
			"data":      map[string]any{"hash": map[string]any{"algorithm": "sha256", "value": hex.EncodeToString(digest)}},
			"signature": map[string]any{"content": sig, "publicKey": map[string]any{"content": certPEM}},
		},
	})
	if err != nil {
		tb.Fatal(err)
	}
	return b
}

// entry logs body at tree.Index of a tree of tree.Size leaves (the others
// are filler), with its signed entry timestamp, proof and checkpoint.
func (f *Forge) entry(tb testing.TB, body []byte, tree Tree) map[string]any {
	tb.Helper()
	if tree.Size == 0 {
		tree = Tree{Index: 0, Size: 1}
	}
	leaves := make([][]byte, tree.Size)
	for i := range leaves {
		leaves[i] = leafHash([]byte(fmt.Sprintf("filler %d", i)))
	}
	leaves[tree.Index] = leafHash(body)
	root := subtreeHash(leaves)
	proof := inclusionPath(leaves, tree.Index)
	logIndex := tree.Index + 1000
	set := f.sign(tb, setPayload(body, f.Now.Unix(), f.LogID(), logIndex))
	note := fmt.Sprintf("rekor.invalid - 1\n%d\n%s\n", tree.Size, base64.StdEncoding.EncodeToString(root))
	noteSig := append(append([]byte(nil), f.LogID()[:4]...), f.sign(tb, []byte(note))...)
	return map[string]any{
		"logIndex": fmt.Sprint(logIndex), "logId": map[string]any{"keyId": f.LogID()},
		"kindVersion":      map[string]any{"kind": "hashedrekord", "version": "0.0.1"},
		"integratedTime":   fmt.Sprint(f.Now.Unix()),
		"inclusionPromise": map[string]any{"signedEntryTimestamp": set},
		"inclusionProof": map[string]any{
			"logIndex": fmt.Sprint(tree.Index), "rootHash": root, "treeSize": fmt.Sprint(tree.Size), "hashes": proof,
			"checkpoint": map[string]any{"envelope": note + "\n" + SigPrefix + "rekor.invalid " + base64.StdEncoding.EncodeToString(noteSig) + "\n"},
		},
		"canonicalizedBody": body,
	}
}

// SigPrefix starts a signed note's signature line: an em dash and a space.
const SigPrefix = "\u2014 "

func (f *Forge) sign(tb testing.TB, msg []byte) []byte {
	tb.Helper()
	sum := sha256.Sum256(msg)
	sig, err := ecdsa.SignASN1(rand.Reader, f.logKey, sum[:])
	if err != nil {
		tb.Fatal(err)
	}
	return sig
}

func setPayload(body []byte, integrated int64, id []byte, index int64) []byte {
	b, _ := json.Marshal(map[string]any{
		"body": base64.StdEncoding.EncodeToString(body), "integratedTime": integrated,
		"logID": hex.EncodeToString(id), "logIndex": index,
	})
	return b
}

func leafHash(data []byte) []byte {
	h := sha256.New()
	h.Write([]byte{0})
	h.Write(data)
	return h.Sum(nil)
}

func nodeHash(l, r []byte) []byte {
	h := sha256.New()
	h.Write([]byte{1})
	h.Write(l)
	h.Write(r)
	return h.Sum(nil)
}

// split is the largest power of two smaller than n (RFC 6962 §2.1).
func split(n int) int {
	k := 1
	for k*2 < n {
		k *= 2
	}
	return k
}

func subtreeHash(leaves [][]byte) []byte {
	if len(leaves) == 1 {
		return leaves[0]
	}
	k := split(len(leaves))
	return nodeHash(subtreeHash(leaves[:k]), subtreeHash(leaves[k:]))
}

// inclusionPath is RFC 6962's PATH(m, D[n]).
func inclusionPath(leaves [][]byte, m int64) [][]byte {
	if len(leaves) <= 1 {
		return nil
	}
	k := int64(split(len(leaves)))
	if m < k {
		return append(inclusionPath(leaves[:k], m), subtreeHash(leaves[k:]))
	}
	return append(inclusionPath(leaves[k:], m-k), subtreeHash(leaves[:k]))
}

// rawSANExtension is a SAN extension holding one URI, byte for byte.
func rawSANExtension(tb testing.TB, uri string) pkix.Extension {
	tb.Helper()
	v, err := asn1.Marshal([]asn1.RawValue{{Class: asn1.ClassContextSpecific, Tag: 6, Bytes: []byte(uri)}})
	if err != nil {
		tb.Fatal(err)
	}
	return pkix.Extension{Id: asn1.ObjectIdentifier{2, 5, 29, 17}, Critical: true, Value: v}
}
