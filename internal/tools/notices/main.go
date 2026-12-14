package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

type config struct {
	root    string
	out     string // notices file, slash-separated and relative to root
	release string // goreleaser config naming the release targets
	check   bool
}

func main() {
	cfg := config{}
	flag.StringVar(&cfg.root, "root", ".", "module root")
	flag.StringVar(&cfg.out, "out", "THIRD_PARTY_NOTICES", "notices file, relative to the root")
	flag.StringVar(&cfg.release, "release", ".goreleaser.yaml", "goreleaser config, relative to the root")
	flag.BoolVar(&cfg.check, "check", false, "fail when the notices file is stale instead of writing it")
	flag.Parse()
	os.Exit(run(cfg, listLinked, os.Stdout))
}

// lister returns the packages linked into the release binary for each target.
type lister func(root string, targets []target) ([]linkedPackage, error)

// run returns 0 when the file was written or is current, 1 when -check finds
// it stale and 2 when it cannot be built.
func run(cfg config, list lister, out io.Writer) int {
	want, err := generate(cfg, list)
	if err != nil {
		fmt.Fprintln(out, "notices:", err)
		return 2
	}
	if cfg.check {
		return checkFresh(cfg, want, out)
	}
	if err := os.WriteFile(cfg.path(cfg.out), want, 0o600); err != nil {
		fmt.Fprintln(out, "notices:", err)
		return 2
	}
	fmt.Fprintln(out, "notices: wrote", cfg.out)
	return 0
}

func (c config) path(rel string) string {
	return filepath.Join(c.root, filepath.FromSlash(rel))
}

func generate(cfg config, list lister) ([]byte, error) {
	release, err := os.ReadFile(cfg.path(cfg.release))
	if err != nil {
		return nil, fmt.Errorf("read release targets: %w", err)
	}
	targets, err := releaseTargets(string(release))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", cfg.release, err)
	}
	pkgs, err := list(cfg.root, targets)
	if err != nil {
		return nil, err
	}
	files, err := collect(pkgs)
	if err != nil {
		return nil, err
	}
	return render(files), nil
}

// checkFresh compares line content only: a Windows checkout may turn the
// committed LF endings into CRLF, which is not staleness.
func checkFresh(cfg config, want []byte, out io.Writer) int {
	have, err := os.ReadFile(cfg.path(cfg.out))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(out, "notices:", err)
		return 2
	}
	if bytes.Equal(bytes.ReplaceAll(have, []byte("\r\n"), []byte("\n")), want) {
		fmt.Fprintln(out, "notices: ok")
		return 0
	}
	fmt.Fprintf(out, "notices: %s is stale: run `make notices` and commit the result\n", cfg.out)
	return 1
}
