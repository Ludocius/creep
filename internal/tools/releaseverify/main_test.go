package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway/sigstore"
	"github.com/Ludocius/creep/internal/gateway/sigstore/sigstoretest"
	"github.com/Ludocius/creep/internal/selfupdate"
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
		{"a later published release", []string{"-tag", "v0.13.0", "-bundle", fixtures + "v0.13.0-checksums.txt.sigstore.json", fixtures + "v0.13.0-checksums.txt"}, 0, "verifies"},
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

// TestRunNameRule fails a release whose checksums.txt is validly signed
// but lists a name creep update refuses, with selfupdate's own rule
// (pentester P4, #745): an extra artifact named otherwise, another
// version's asset, a name twice, an empty list.
func TestRunNameRule(t *testing.T) {
	f := sigstoretest.New(t)
	root, err := sigstore.ParseTrustedRoot(f.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	sum := strings.Repeat("ab", 32)
	tests := []struct {
		name string
		tag  string
		sums string
		want int
		msg  string
	}{
		{"assets of the version", "v1.2.0", sum + "  creep_1.2.0_linux_amd64.tar.gz\n" + sum + "  creep_1.2.0_windows_amd64.zip\n", 0, "verifies"},
		{"release candidate", "v1.2.0-rc.1", sum + "  creep_1.2.0-rc.1_linux_amd64.tar.gz\n", 0, "verifies"},
		{"an extra artifact named otherwise", "v1.2.0", sum + "  creep_1.2.0_linux_amd64.tar.gz\n" + sum + "  install.sh\n", 1, "not an asset of v1.2.0"},
		{"another version's asset", "v1.2.0", sum + "  creep_1.1.0_linux_amd64.tar.gz\n", 1, "not an asset of"},
		{"a name twice", "v1.2.0", sum + "  creep_1.2.0_linux_amd64.tar.gz\n" + sum + "  creep_1.2.0_linux_amd64.tar.gz\n", 1, "twice"},
		{"a malformed line", "v1.2.0", "abcd  creep_1.2.0_linux_amd64.tar.gz\n", 1, "malformed"},
		{"empty", "v1.2.0", "", 1, "lists no asset"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			id := selfupdate.Signer(tt.tag)
			bundle := f.Sign(t, []byte(tt.sums), sigstoretest.Leaf{SAN: id.SAN, Issuer: id.Issuer, Environment: id.Environment}, sigstoretest.Tree{Index: 2, Size: 5})
			sumsPath, bundlePath := filepath.Join(dir, "checksums.txt"), filepath.Join(dir, "bundle.json")
			if err := os.WriteFile(sumsPath, []byte(tt.sums), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(bundlePath, bundle, 0o600); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			got := run([]string{"-tag", tt.tag, "-bundle", bundlePath, sumsPath}, root, &stdout, &stderr)
			out := stdout.String() + stderr.String()
			if got != tt.want || !strings.Contains(out, tt.msg) {
				t.Fatalf("run = %d, out %q; want %d with %q", got, out, tt.want, tt.msg)
			}
			if tt.want != 0 && !strings.Contains(out, "would refuse") {
				t.Fatalf("out %q does not say creep update would refuse it", out)
			}
		})
	}
}

// TestRunEnvironment fails a release signed by the right workflow at the
// right tag, but by a job that did not run in the release environment, so
// without the maintainer's approval (#795, ADR 0047).
func TestRunEnvironment(t *testing.T) {
	f := sigstoretest.New(t)
	root, err := sigstore.ParseTrustedRoot(f.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	id := selfupdate.Signer("v1.2.0")
	sums := []byte(strings.Repeat("ab", 32) + "  creep_1.2.0_linux_amd64.tar.gz\n")
	tests := []struct {
		name string
		leaf sigstoretest.Leaf
		want int
		msg  string
	}{
		{"release", sigstoretest.Leaf{Environment: id.Environment}, 0, "verifies"},
		{"none", sigstoretest.Leaf{}, 1, "names no deployment environment"},
		{"another", sigstoretest.Leaf{Environment: "release-tag"}, 1, "deployment environment"},
		{"malformed", sigstoretest.Leaf{RawEnvironment: []byte("release")}, 1, "malformed extension"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			tt.leaf.SAN, tt.leaf.Issuer = id.SAN, id.Issuer
			sumsPath, bundlePath := filepath.Join(dir, "checksums.txt"), filepath.Join(dir, "bundle.json")
			if err := errors.Join(os.WriteFile(sumsPath, sums, 0o600), os.WriteFile(bundlePath, f.Sign(t, sums, tt.leaf, sigstoretest.Tree{}), 0o600)); err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			got := run([]string{"-tag", "v1.2.0", "-bundle", bundlePath, sumsPath}, root, &stdout, &stderr)
			if out := stdout.String() + stderr.String(); got != tt.want || !strings.Contains(out, tt.msg) {
				t.Fatalf("run = %d, out %q; want %d with %q", got, out, tt.want, tt.msg)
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
