package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway/sigstore"
	"github.com/Ludocius/creep/internal/gateway/sigstore/sigstoretest"
)

const (
	oldBinary = "old binary"
	newBinary = "new binary"
)

// fakeRelease is an in-memory GitHub release signed by a forged Sigstore.
type fakeRelease struct {
	files   map[string][]byte // by URL
	fetched []string
	probe   string // what the new binary's version reports; "" is the tag
}

func (r *fakeRelease) fetch(_ context.Context, url string, max int64) ([]byte, error) {
	r.fetched = append(r.fetched, url)
	b, ok := r.files[url]
	if !ok {
		return nil, fmt.Errorf("status 404 for %s", url)
	}
	if int64(len(b)) > max {
		return nil, errors.New("response too large")
	}
	return b, nil
}

// release is what a test changes before the fake serves it.
type release struct {
	tag, goos      string
	archive        []byte // nil builds one holding newBinary
	sums           string // "" lists the archive and an SBOM
	signedAs       string // the tag in the signer identity; "" is tag
	signer         string // the SAN; "" is the release workflow at signedAs
	latest         string // the API answer; "" names tag
	environment    string // the signing job's; "" is the release environment
	noEnvironment  bool
	rawEnvironment []byte // the extension's bytes, unencoded
}

func newFake(t *testing.T, f *sigstoretest.Forge, r release) *fakeRelease {
	t.Helper()
	name := assetName(r.tag, r.goos, "amd64")
	if r.archive == nil {
		r.archive = archiveWith(t, r.goos == "windows", map[string]string{binaryName(r.goos): newBinary, "LICENSE": "license"})
	}
	if r.sums == "" {
		sum := sha256.Sum256(r.archive)
		r.sums = hex.EncodeToString(sum[:]) + "  " + name + "\n" + strings.Repeat("0", 64) + "  " + name + ".sbom.json\n"
	}
	if r.signedAs == "" {
		r.signedAs = r.tag
	}
	if r.signer == "" {
		r.signer = signerSAN + r.signedAs
	}
	if r.latest == "" {
		r.latest = fmt.Sprintf(`{"tag_name":%q,"draft":false,"prerelease":false}`, r.tag)
	}
	base := downloadURL + r.tag + "/"
	return &fakeRelease{files: map[string][]byte{
		latestURL:                            []byte(r.latest),
		base + "checksums.txt":               []byte(r.sums),
		base + "checksums.txt.sigstore.json": f.Sign(t, []byte(r.sums), signingLeaf(r), sigstoretest.Tree{Index: 3, Size: 7}),
		base + name:                          r.archive,
	}}
}

// signingLeaf is the certificate r is signed with: the release
// environment's, unless r says otherwise.
func signingLeaf(r release) sigstoretest.Leaf {
	leaf := sigstoretest.Leaf{SAN: r.signer, Issuer: SignerIssuer, Environment: SignerEnvironment}
	switch {
	case r.noEnvironment:
		leaf.Environment = ""
	case r.rawEnvironment != nil:
		leaf.Environment, leaf.RawEnvironment = "", r.rawEnvironment
	case r.environment != "":
		leaf.Environment = r.environment
	}
	return leaf
}

func archiveWith(t *testing.T, zipped bool, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	if zipped {
		zw := zip.NewWriter(&buf)
		for name, body := range files {
			w, err := zw.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			_, _ = w.Write([]byte(body))
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(body))
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func (r *fakeRelease) deps(root *sigstore.TrustedRoot, target error) Deps {
	return Deps{
		Fetch: r.fetch,
		Root:  root,
		Probe: func(_ context.Context, path string) (string, error) {
			b, err := os.ReadFile(path)
			if err != nil || string(b) != newBinary {
				return "", fmt.Errorf("probe ran %q: %v", b, err)
			}
			if r.probe != "" {
				return r.probe, nil
			}
			return r.latestTag(), nil
		},
		CheckTarget: func(string) error { return target },
	}
}

func (r *fakeRelease) latestTag() string {
	tag, _, err := parseLatest(r.files[latestURL])
	if err != nil {
		return ""
	}
	return tag
}

// installedAt writes the old binary in a fresh directory.
func installedAt(t *testing.T, goos string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "bin", binaryName(goos))
	if err := os.MkdirAll(filepath.Dir(exe), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte(oldBinary), 0o600); err != nil {
		t.Fatal(err)
	}
	return exe
}
