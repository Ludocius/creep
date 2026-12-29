package selfupdate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/Ludocius/creep/internal/gateway/sigstore"
)

var (
	// ErrUntagged means the running build has no release version to
	// compare, and --from-untagged was not given.
	ErrUntagged = errors.New("this build is not a release tag, so a downgrade cannot be ruled out; pass --from-untagged to replace it anyway")
	// ErrDowngrade means the latest release is older than the running one.
	ErrDowngrade = errors.New("the latest release is older than this build; refusing to downgrade")
	// ErrVerify means the release's signature did not verify.
	ErrVerify = errors.New("release signature not verified")
	// ErrUnsafeTarget means the binary cannot be replaced safely.
	ErrUnsafeTarget = errors.New("binary cannot be replaced safely")
)

// Deps are Run's outside effects; production wires the gateway.
type Deps struct {
	// Fetch GETs a release URL, at most max bytes.
	Fetch func(ctx context.Context, url string, max int64) ([]byte, error)
	// Root is the trusted root the release's bundle must chain to.
	Root *sigstore.TrustedRoot
	// Probe runs a binary's version and returns the version it names.
	Probe func(ctx context.Context, path string) (string, error)
	// CheckTarget refuses a binary another user could swap.
	CheckTarget func(exe string) error
}

// Options describe the running binary.
type Options struct {
	Current      string // its version
	Exe          string // os.Executable, links not yet resolved
	FromUntagged bool   // --from-untagged
	GoInstalled  bool   // built by go install from the module proxy
	GOOS, GOARCH string
	Getenv       func(string) string // GOBIN and GOPATH
	Home         string
	// CheckTimeout, when set, bounds the latest-release request alone, so
	// update.mode auto waits no longer than notify on a GitHub that does
	// not answer; only the download after a newer tag keeps ctx's bound.
	CheckTimeout time.Duration
}

// Result says what Run did.
type Result struct {
	From, To string
	Path     string // the real path replaced, or that would have been
	Backup   string // the old binary, after a replace
	UpToDate bool   // nothing newer: nothing replaced
}

// Latest returns the latest final release tag, for the update check.
func Latest(ctx context.Context, d Deps) (string, error) {
	tag, _, err := latestRelease(ctx, d, 0)
	return tag, err
}

// Newer reports whether tag is a later release than current; false when
// either is not a release tag.
func Newer(tag, current string) bool {
	t, ok := parseVersion(releaseTag, tag)
	c, ok2 := parseVersion(runningTag, current)
	return ok && ok2 && t.newer(c)
}

// Run updates the binary as the package doc describes.
func Run(ctx context.Context, d Deps, o Options) (Result, error) {
	real, err := filepath.EvalSymlinks(o.Exe)
	if err == nil {
		real, err = filepath.Abs(real)
	}
	if err != nil {
		return Result{}, fmt.Errorf("resolve the running binary: %w", err)
	}
	res := Result{From: o.Current, Path: real}
	if m := managedBy(real, o.GoInstalled, goBins(o.Getenv, o.Home)); m != nil {
		return res, m
	}
	current, tagged := parseVersion(runningTag, o.Current)
	if !tagged && !o.FromUntagged {
		return res, ErrUntagged
	}
	if err := d.CheckTarget(real); err != nil {
		return res, fmt.Errorf("%w: %w", ErrUnsafeTarget, err)
	}
	tag, latest, err := latestRelease(ctx, d, o.CheckTimeout)
	if err != nil {
		return res, err
	}
	res.To = tag
	if tagged && !latest.newer(current) {
		if current.newer(latest) {
			return res, fmt.Errorf("%w: %s is older than %s", ErrDowngrade, tag, o.Current)
		}
		res.UpToDate = true
		return res, nil
	}
	binary, err := verifiedBinary(ctx, d, tag, o.GOOS, o.GOARCH)
	if err != nil {
		return res, err
	}
	res.Backup, err = install(ctx, d, real, binary, tag)
	return res, err
}

// latestRelease asks for the latest release, within timeout when it is set.
func latestRelease(ctx context.Context, d Deps, timeout time.Duration) (string, version, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	body, err := d.Fetch(ctx, latestURL, maxLatestBytes)
	if err != nil {
		return "", version{}, err
	}
	return parseLatest(body)
}

// verifiedBinary downloads checksums.txt, its bundle and the archive,
// verifies them and returns the binary inside.
func verifiedBinary(ctx context.Context, d Deps, tag, goos, goarch string) ([]byte, error) {
	base := downloadURL + tag + "/"
	sums, err := d.Fetch(ctx, base+"checksums.txt", maxChecksumBytes)
	if err != nil {
		return nil, err
	}
	bundle, err := d.Fetch(ctx, base+"checksums.txt.sigstore.json", maxBundleBytes)
	if err != nil {
		return nil, fmt.Errorf("%w: no bundle: %w", ErrVerify, err)
	}
	if err := sigstore.Verify(d.Root, bundle, sums, Signer(tag)); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrVerify, err)
	}
	name := assetName(tag, goos, goarch)
	want, err := checksumFor(sums, tag, name)
	if err != nil {
		return nil, err
	}
	archive, err := d.Fetch(ctx, base+name, maxArchiveBytes)
	if err != nil {
		return nil, err
	}
	if got := sha256.Sum256(archive); !bytes.Equal(got[:], want) {
		return nil, fmt.Errorf("%w: %s does not match checksums.txt", ErrRelease, name)
	}
	return extractBinary(archive, goos == "windows", binaryName(goos))
}

// Signer is the identity creep update requires of tag's checksums.txt: the
// release workflow at that tag, from GitHub's OIDC issuer, in a job of the
// release environment. The release workflow checks the same identity
// (internal/tools/releaseverify).
func Signer(tag string) sigstore.Identity {
	return sigstore.Identity{SAN: signerSAN + tag, Issuer: SignerIssuer, Environment: SignerEnvironment}
}
