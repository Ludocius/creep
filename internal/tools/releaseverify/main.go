package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"

	"github.com/Ludocius/creep/internal/gateway/sigstore"
	"github.com/Ludocius/creep/internal/selfupdate"
)

// maxFile bounds each file read; checksums.txt and its bundle are a few KB.
const maxFile = 1 << 20

// tagPattern is a release tag, final or candidate, as release.yml pushes.
var tagPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$`)

func main() {
	root, err := sigstore.PublicGood()
	if err != nil {
		fmt.Fprintf(os.Stderr, "releaseverify: %v\n", err)
		os.Exit(1)
	}
	os.Exit(run(os.Args[1:], root, os.Stdout, os.Stderr))
}

// run verifies -bundle over the checksums file argument for -tag, then the
// names the file lists; 0 when creep update would accept both, 1 when it
// would not, 2 on bad usage. It does not check that every platform's
// archive is listed.
func run(args []string, root *sigstore.TrustedRoot, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("releaseverify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	tag := fs.String("tag", "", "the release tag, such as v0.12.0")
	bundlePath := fs.String("bundle", "", "the checksums.txt.sigstore.json bundle")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 || *bundlePath == "" || !tagPattern.MatchString(*tag) {
		fmt.Fprintln(stderr, "usage: releaseverify -tag vX.Y.Z[-rc.N] -bundle checksums.txt.sigstore.json checksums.txt")
		return 2
	}
	sums, err := readBounded(fs.Arg(0))
	if err != nil {
		fmt.Fprintf(stderr, "releaseverify: %v\n", err)
		return 1
	}
	bundle, err := readBounded(*bundlePath)
	if err != nil {
		fmt.Fprintf(stderr, "releaseverify: %v\n", err)
		return 1
	}
	if err := sigstore.Verify(root, bundle, sums, selfupdate.Signer(*tag)); err != nil {
		fmt.Fprintf(stderr, "releaseverify: creep update would refuse %s: %v\n", *tag, err)
		return 1
	}
	// The same name rule creep update applies: a signed list naming another
	// version's asset, or anything else, would ship a release no creep
	// update installs.
	if _, err := selfupdate.Checksums(sums, *tag); err != nil {
		fmt.Fprintf(stderr, "releaseverify: creep update would refuse %s: %v\n", *tag, err)
		return 1
	}
	fmt.Fprintf(stdout, "releaseverify: %s checksums.txt verifies as creep update checks it\n", *tag)
	return 0
}

// readBounded reads a regular file of at most maxFile bytes.
func readBounded(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFile {
		return nil, fmt.Errorf("%s: not a regular file of at most %d bytes", path, maxFile)
	}
	return os.ReadFile(path)
}
