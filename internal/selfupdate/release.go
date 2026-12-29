package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Where releases live, and who signs them; code, not config (threat model
// U5).
const (
	latestURL   = "https://api.github.com/repos/Ludocius/creep/releases/latest"
	downloadURL = "https://github.com/Ludocius/creep/releases/download/"
	signerSAN   = "https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/"
	// SignerIssuer is the OIDC issuer of the release workflow's identity.
	SignerIssuer = "https://token.actions.githubusercontent.com"
	// SignerEnvironment is the deployment environment the signing job must
	// have run in. GitHub names it only after the maintainer approved the
	// job, so a workflow that signs without that approval is refused.
	SignerEnvironment = "release"
)

// Size caps of each download; a larger answer is refused.
const (
	maxLatestBytes   = 1 << 20
	maxChecksumBytes = 64 << 10
	maxBundleBytes   = 1 << 20
	maxArchiveBytes  = 256 << 20
	maxBinaryBytes   = 256 << 20
)

// ErrRelease means the release itself is not one Run installs: a malformed
// answer, a tag that is not a final vMAJOR.MINOR.PATCH, an asset missing
// from checksums.txt, a digest mismatch or an archive without exactly one
// creep binary.
var ErrRelease = errors.New("release refused")

type latestJSON struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// parseLatest reads the API's latest release and keeps only a final tag.
func parseLatest(body []byte) (string, version, error) {
	var l latestJSON
	if err := json.Unmarshal(body, &l); err != nil {
		return "", version{}, fmt.Errorf("%w: latest release: %w", ErrRelease, err)
	}
	v, ok := parseVersion(releaseTag, l.TagName)
	if !ok || l.Draft || l.Prerelease {
		return "", version{}, fmt.Errorf("%w: latest release %q is not a final vMAJOR.MINOR.PATCH release", ErrRelease, printable(l.TagName))
	}
	return l.TagName, v, nil
}

// assetName is the archive goreleaser writes for one platform.
func assetName(tag, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("creep_%s_%s_%s%s", strings.TrimPrefix(tag, "v"), goos, goarch, ext)
}

// Checksums reads checksums.txt as creep update does and returns each
// listed digest by name. Every line must be "<sha256 hex>  <name>", every
// name must start with creep_<version>_ (an asset of tag, so a list signed
// for one version names no other) and no name may repeat. The release
// workflow applies the same rule before publishing
// (internal/tools/releaseverify), so creep update refuses no name in a
// release that passed. The rule covers the names listed, not that every
// platform's archive is present: checksumFor refuses a missing one.
func Checksums(sums []byte, tag string) (map[string][]byte, error) {
	prefix := "creep_" + strings.TrimPrefix(tag, "v") + "_"
	digests := map[string][]byte{}
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		sum, file, ok := strings.Cut(sc.Text(), "  ")
		digest, err := hex.DecodeString(sum)
		if !ok || err != nil || len(digest) != sha256.Size {
			return nil, fmt.Errorf("%w: malformed checksums.txt line", ErrRelease)
		}
		if !strings.HasPrefix(file, prefix) {
			return nil, fmt.Errorf("%w: checksums.txt lists %q, not an asset of %s", ErrRelease, printable(file), printable(tag))
		}
		if _, dup := digests[file]; dup {
			return nil, fmt.Errorf("%w: checksums.txt lists %s twice", ErrRelease, printable(file))
		}
		digests[file] = digest
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%w: checksums.txt: %w", ErrRelease, err)
	}
	if len(digests) == 0 {
		return nil, fmt.Errorf("%w: checksums.txt lists no asset", ErrRelease)
	}
	return digests, nil
}

// checksumFor returns the digest checksums.txt lists for name, after
// Checksums accepted the whole file.
func checksumFor(sums []byte, tag, name string) ([]byte, error) {
	digests, err := Checksums(sums, tag)
	if err != nil {
		return nil, err
	}
	want, ok := digests[name]
	if !ok {
		return nil, fmt.Errorf("%w: checksums.txt does not list %s", ErrRelease, name)
	}
	return want, nil
}

// binaryName is the file the archive must hold at its root.
func binaryName(goos string) string {
	if goos == "windows" {
		return "creep.exe"
	}
	return "creep"
}

// extractBinary returns the one regular file named binary at the root of
// a .zip or .tar.gz, at most maxBinaryBytes.
func extractBinary(archive []byte, zipped bool, binary string) ([]byte, error) {
	if zipped {
		return fromZip(archive, binary)
	}
	return fromTarGz(archive, binary)
}

func fromZip(archive []byte, binary string) ([]byte, error) {
	r, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("%w: archive: %w", ErrRelease, err)
	}
	var out []byte
	for _, f := range r.File {
		if f.Name != binary {
			continue
		}
		if out != nil || !f.Mode().IsRegular() {
			return nil, fmt.Errorf("%w: archive holds %s twice or not as a file", ErrRelease, binary)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("%w: archive: %w", ErrRelease, err)
		}
		out, err = readCapped(rc)
		_ = rc.Close()
		if err != nil {
			return nil, err
		}
	}
	return found(out, binary)
}

func fromTarGz(archive []byte, binary string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("%w: archive: %w", ErrRelease, err)
	}
	tr := tar.NewReader(gz)
	var out []byte
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return found(out, binary)
		}
		if err != nil {
			return nil, fmt.Errorf("%w: archive: %w", ErrRelease, err)
		}
		if h.Name != binary {
			continue
		}
		if out != nil || h.Typeflag != tar.TypeReg {
			return nil, fmt.Errorf("%w: archive holds %s twice or not as a file", ErrRelease, binary)
		}
		if out, err = readCapped(tr); err != nil {
			return nil, err
		}
	}
}

func readCapped(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxBinaryBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: archive: %w", ErrRelease, err)
	}
	if len(b) > maxBinaryBytes || len(b) == 0 {
		return nil, fmt.Errorf("%w: binary is empty or over %d bytes", ErrRelease, maxBinaryBytes)
	}
	return b, nil
}

func found(out []byte, binary string) ([]byte, error) {
	if out == nil {
		return nil, fmt.Errorf("%w: archive holds no %s at its root", ErrRelease, binary)
	}
	return out, nil
}

// printable cuts a value from the network to 64 printable ASCII bytes, so
// an error never carries terminal escapes or a flood.
func printable(s string) string {
	var b strings.Builder
	for _, r := range s {
		if b.Len() >= 64 {
			b.WriteString("...")
			break
		}
		if r < 0x20 || r > 0x7e {
			r = '?'
		}
		b.WriteRune(r)
	}
	return b.String()
}
