package sigstore

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// verifyEntry checks the log entry against the trusted root and returns the
// time the log integrated it, the only clock certificate checks use.
func verifyEntry(root *TrustedRoot, e tlogEntryJSON) (time.Time, error) {
	if e.KindVersion.Kind != "hashedrekord" || e.KindVersion.Version != "0.0.1" {
		return time.Time{}, fmt.Errorf("%w: entry kind %s %s", ErrBundle, e.KindVersion.Kind, e.KindVersion.Version)
	}
	log, ok := root.tlogs[hex.EncodeToString(e.LogID.KeyID)]
	if !ok {
		return time.Time{}, fmt.Errorf("%w: entry from a log the trusted root does not hold", ErrSignature)
	}
	integrated := time.Unix(e.IntegratedTime, 0).UTC()
	if e.IntegratedTime <= 0 || !log.window.contains(integrated) {
		return time.Time{}, fmt.Errorf("%w: integrated time %s outside the log key's validity", ErrSignature, integrated)
	}
	if err := verifySET(log, e); err != nil {
		return time.Time{}, err
	}
	if err := verifyInclusion(log, e); err != nil {
		return time.Time{}, err
	}
	return integrated, nil
}

// verifySET checks the signed entry timestamp: the log's signature over the
// canonical JSON of body, integrated time, log ID and index.
func verifySET(log transparencyLog, e tlogEntryJSON) error {
	if e.InclusionPromise == nil || len(e.InclusionPromise.SignedEntryTimestamp) == 0 {
		return fmt.Errorf("%w: no signed entry timestamp", ErrSignature)
	}
	sum := sha256.Sum256(setPayload(e))
	if !ecdsa.VerifyASN1(log.key, sum[:], e.InclusionPromise.SignedEntryTimestamp) {
		return fmt.Errorf("%w: signed entry timestamp does not verify", ErrSignature)
	}
	return nil
}

// setPayload is the canonical JSON the signed entry timestamp signs.
// encoding/json writes map keys sorted with no spaces, which for these
// field types is RFC 8785.
func setPayload(e tlogEntryJSON) []byte {
	payload, _ := json.Marshal(map[string]any{ // strings and integers always marshal
		"body":           base64.StdEncoding.EncodeToString(e.CanonicalizedBody),
		"integratedTime": e.IntegratedTime,
		"logID":          hex.EncodeToString(e.LogID.KeyID),
		"logIndex":       e.LogIndex,
	})
	return payload
}

// verifyInclusion checks the RFC 6962 inclusion proof of the entry's body
// up to the root hash, and the checkpoint that signs that root.
func verifyInclusion(log transparencyLog, e tlogEntryJSON) error {
	p := e.InclusionProof
	if p == nil {
		return fmt.Errorf("%w: no inclusion proof", ErrSignature)
	}
	if err := checkProof(p.LogIndex, p.TreeSize, hashLeaf(e.CanonicalizedBody), p.Hashes, p.RootHash); err != nil {
		return err
	}
	return verifyCheckpoint(log, p.Checkpoint.Envelope, p.TreeSize, p.RootHash)
}

func hashLeaf(data []byte) []byte {
	h := sha256.New()
	h.Write([]byte{0})
	h.Write(data)
	return h.Sum(nil)
}

func hashChildren(l, r []byte) []byte {
	h := sha256.New()
	h.Write([]byte{1})
	h.Write(l)
	h.Write(r)
	return h.Sum(nil)
}

// checkProof is the inclusion proof verification of RFC 9162 §2.1.3.2.
func checkProof(index, size int64, leaf []byte, path [][]byte, root []byte) error {
	if index < 0 || size <= 0 || index >= size || len(path) > 64 {
		return fmt.Errorf("%w: inclusion proof index %d of %d", ErrSignature, index, size)
	}
	fn, sn := index, size-1
	r := leaf
	for _, p := range path {
		if sn == 0 || len(p) != sha256.Size {
			return fmt.Errorf("%w: inclusion proof is malformed", ErrSignature)
		}
		if fn&1 == 1 || fn == sn {
			r = hashChildren(p, r)
			for fn&1 == 0 && fn != 0 {
				fn >>= 1
				sn >>= 1
			}
		} else {
			r = hashChildren(r, p)
		}
		fn >>= 1
		sn >>= 1
	}
	if sn != 0 || !bytes.Equal(r, root) {
		return fmt.Errorf("%w: inclusion proof does not reach the root hash", ErrSignature)
	}
	return nil
}

// sigPrefix starts each signature line of a signed note: an em dash and a
// space.
const sigPrefix = "\u2014 "

// verifyCheckpoint checks a signed note: origin, tree size and root hash
// lines, a blank line, then "<sigPrefix><name> <base64(key hint ||
// signature)>" lines. One signature whose key hint is the log ID's first
// four bytes must verify over the note's body by the log key, and the body
// must name the proof's tree size and root hash.
func verifyCheckpoint(log transparencyLog, note string, size int64, root []byte) error {
	body, sigs, ok := strings.Cut(note, "\n\n")
	if !ok {
		return fmt.Errorf("%w: checkpoint has no signature block", ErrSignature)
	}
	lines := strings.Split(body, "\n")
	if len(lines) < 3 || lines[1] != strconv.FormatInt(size, 10) || lines[2] != base64.StdEncoding.EncodeToString(root) {
		return fmt.Errorf("%w: checkpoint does not name the proof's tree", ErrSignature)
	}
	sum := sha256.Sum256([]byte(body + "\n"))
	for _, line := range strings.Split(sigs, "\n") {
		if checkpointSigned(log, line, sum[:]) {
			return nil
		}
	}
	return fmt.Errorf("%w: checkpoint is not signed by the log", ErrSignature)
}

func checkpointSigned(log transparencyLog, line string, digest []byte) bool {
	rest, ok := strings.CutPrefix(line, sigPrefix)
	if !ok {
		return false
	}
	_, enc, ok := strings.Cut(rest, " ")
	if !ok {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil || len(raw) < 5 || !bytes.Equal(raw[:4], log.id[:4]) {
		return false
	}
	return ecdsa.VerifyASN1(log.key, digest, raw[4:])
}
