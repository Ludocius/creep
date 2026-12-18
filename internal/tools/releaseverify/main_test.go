package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway/sigstore"
)

const fixtures = "../../gateway/sigstore/testdata/"

// TestRun accepts the published v0.10.1 checksums.txt exactly as creep
// update would, and fails the release on anything creep update refuses
// (auditor A1): another tag, a changed file, a bundle that is not v1
// Rekor, a missing or oversized file, bad usage.
func TestRun(t *testing.T) {
	root, err := sigstore.PublicGood()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	sums, bundle := fixtures+"v0.10.1-checksums.txt", fixtures+"v0.10.1-checksums.txt.sigstore.json"
	tampered := writeEdited(t, dir, "tampered.txt", sums, func(b []byte) []byte { b[0] ^= 1; return b })
	dsse := writeEdited(t, dir, "dsse.json", bundle, func(b []byte) []byte {
		return bytes.Replace(b, []byte(`"messageSignature"`), []byte(`"dsseEnvelope"`), 1)
	})
	v2 := writeEdited(t, dir, "v2.json", bundle, func(b []byte) []byte {
		return bytes.Replace(b, []byte(`"0.0.1"`), []byte(`"0.0.2"`), 1)
	})
	big := filepath.Join(dir, "big.txt")
	if err := os.WriteFile(big, make([]byte, maxFile+1), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		args []string
		want int
		msg  string
	}{
		{"published release", []string{"-tag", "v0.10.1", "-bundle", bundle, sums}, 0, "verifies"},
		{"another tag", []string{"-tag", "v0.10.2", "-bundle", bundle, sums}, 1, "would refuse"},
		{"changed checksums", []string{"-tag", "v0.10.1", "-bundle", bundle, tampered}, 1, "would refuse"},
		{"DSSE bundle", []string{"-tag", "v0.10.1", "-bundle", dsse, sums}, 1, "would refuse"},
		{"another entry version", []string{"-tag", "v0.10.1", "-bundle", v2, sums}, 1, "would refuse"},
		{"missing bundle", []string{"-tag", "v0.10.1", "-bundle", filepath.Join(dir, "none"), sums}, 1, "releaseverify:"},
		{"oversized checksums", []string{"-tag", "v0.10.1", "-bundle", bundle, big}, 1, "at most"},
		{"a directory", []string{"-tag", "v0.10.1", "-bundle", dir, sums}, 1, "regular file"},
		{"tag that is not a release", []string{"-tag", "main", "-bundle", bundle, sums}, 2, "usage"},
		{"no bundle", []string{"-tag", "v0.10.1", sums}, 2, "usage"},
		{"no checksums", []string{"-tag", "v0.10.1", "-bundle", bundle}, 2, "usage"},
		{"unknown flag", []string{"-insecure"}, 2, "insecure"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			got := run(tt.args, root, &stdout, &stderr)
			if got != tt.want || !strings.Contains(stdout.String()+stderr.String(), tt.msg) {
				t.Fatalf("run = %d, out %q, err %q; want %d with %q", got, stdout.String(), stderr.String(), tt.want, tt.msg)
			}
		})
	}
}

func writeEdited(t *testing.T, dir, name, from string, edit func([]byte) []byte) string {
	t.Helper()
	b, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, edit(b), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
