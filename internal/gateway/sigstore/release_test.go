package sigstore

import (
	"errors"
	"os"
	"testing"
)

const (
	realTag         = "v0.10.1"
	realSAN         = "https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/" + realTag
	realIssuer      = "https://token.actions.githubusercontent.com"
	realEnvironment = "release"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestVerifyPublishedRelease verifies the real v0.10.1 checksums.txt and
// its bundle offline against the pinned root, and refuses each change a
// substituted or replayed release would need (ADR 0047, threat model U1, U2).
func TestVerifyPublishedRelease(t *testing.T) {
	root, err := PublicGood()
	if err != nil {
		t.Fatal(err)
	}
	sums := readFixture(t, "v0.10.1-checksums.txt")
	bundle := readFixture(t, "v0.10.1-checksums.txt.sigstore.json")
	tampered := append([]byte(nil), sums...)
	tampered[0] ^= 1
	tests := []struct {
		name     string
		artifact []byte
		id       Identity
		want     error
	}{
		{"verifies", sums, Identity{realSAN, realIssuer, realEnvironment}, nil},
		{"tampered checksums", tampered, Identity{realSAN, realIssuer, realEnvironment}, ErrSignature},
		{"another tag (replay)", sums, Identity{"https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/v0.12.0", realIssuer, realEnvironment}, ErrIdentity},
		{"another repository", sums, Identity{"https://github.com/sneakercreepers/creep/.github/workflows/release.yml@refs/tags/" + realTag, realIssuer, realEnvironment}, ErrIdentity},
		{"another environment", sums, Identity{realSAN, realIssuer, "release-tag"}, ErrIdentity},
		{"another issuer", sums, Identity{realSAN, "https://accounts.google.com", realEnvironment}, ErrIdentity},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Verify(root, bundle, tt.artifact, tt.id)
			if tt.want == nil && err != nil {
				t.Fatalf("Verify: %v", err)
			}
			if tt.want != nil && !errors.Is(err, tt.want) {
				t.Fatalf("Verify = %v, want %v", err, tt.want)
			}
		})
	}
}

// TestVerifyLaterRelease pins that a release made since the owner, the
// workflow and the release environment took today's shape verifies with the
// identity creep update asks for (#795).
func TestVerifyLaterRelease(t *testing.T) {
	root, err := PublicGood()
	if err != nil {
		t.Fatal(err)
	}
	const san = "https://github.com/Ludocius/creep/.github/workflows/release.yml@refs/tags/v0.13.0"
	sums, bundle := readFixture(t, "v0.13.0-checksums.txt"), readFixture(t, "v0.13.0-checksums.txt.sigstore.json")
	if err := Verify(root, bundle, sums, Identity{san, realIssuer, realEnvironment}); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}
