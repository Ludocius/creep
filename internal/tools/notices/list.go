package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
)

// target is one release build: .goreleaser.yaml builds every goos × goarch
// with CGO_ENABLED=0 (internal/tools/budget's TestReachTargetsMatchRelease
// fails when the release grows another shape, such as build tags).
type target struct{ goos, goarch string }

var (
	flowList  = regexp.MustCompile(`(?m)^\s*(?:-\s+)?(goos|goarch):\s*\[([^\]]*)\]`)
	targetArg = regexp.MustCompile(`^[a-z0-9]+$`)
)

// releaseTargets reads the goos and goarch lists of the one build in a
// goreleaser config.
func releaseTargets(config string) ([]target, error) {
	lists := map[string][][]string{}
	for _, m := range flowList.FindAllStringSubmatch(config, -1) {
		var values []string
		for _, v := range strings.Split(m[2], ",") {
			v = strings.TrimSpace(v)
			if !targetArg.MatchString(v) {
				return nil, fmt.Errorf("%s value %q is not a plain name", m[1], v)
			}
			values = append(values, v)
		}
		lists[m[1]] = append(lists[m[1]], values)
	}
	if len(lists["goos"]) != 1 || len(lists["goarch"]) != 1 {
		return nil, fmt.Errorf("want one goos and one goarch list, found %d and %d", len(lists["goos"]), len(lists["goarch"]))
	}
	var targets []target
	for _, goos := range lists["goos"][0] {
		for _, goarch := range lists["goarch"][0] {
			targets = append(targets, target{goos, goarch})
		}
	}
	return targets, nil
}

// linkedPackage is the subset of `go list -json` the notices need.
type linkedPackage struct {
	ImportPath string
	Dir        string
	Root       string `json:"-"` // GOROOT for a standard package, from go env
	Standard   bool
	Module     *struct {
		Path string
		Main bool
		Dir  string
	}
}

// listLinked lists the packages `go build ./cmd/creep` links for each target.
// A standard package's Root comes from go env GOROOT: go list reports the
// root of a same-named module for some vendored ones
// (vendor/golang.org/x/sys/cpu).
func listLinked(root string, targets []target) ([]linkedPackage, error) {
	out, err := goOutput(root, nil, "env", "GOROOT")
	if err != nil {
		return nil, err
	}
	goroot := strings.TrimSpace(string(out))
	if goroot == "" {
		return nil, fmt.Errorf("go env GOROOT is empty")
	}
	var all []linkedPackage
	for _, t := range targets {
		env := []string{"GOOS=" + t.goos, "GOARCH=" + t.goarch, "CGO_ENABLED=0"}
		out, err := goOutput(root, env, "list", "-deps", "-json=ImportPath,Dir,Standard,Module", "./cmd/creep")
		if err != nil {
			return nil, err
		}
		pkgs, err := decodePackages(out)
		if err != nil {
			return nil, fmt.Errorf("go list %s/%s: %w", t.goos, t.goarch, err)
		}
		for i := range pkgs {
			if pkgs[i].Standard {
				pkgs[i].Root = goroot
			}
		}
		all = append(all, pkgs...)
	}
	return all, nil
}

// goOutput runs the go command in root. A go.work above the root or tags in
// the caller's GOFLAGS must not change the linked set.
func goOutput(root string, env []string, args ...string) ([]byte, error) {
	cmd := exec.Command("go", args...) //nolint:gosec // G204: fixed go subcommands, never user input
	cmd.Dir = root
	cmd.Env = append(append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=readonly"), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go %s %s: %w\n%s", strings.Join(env, " "), strings.Join(args, " "), err, bytes.TrimSpace(stderr.Bytes()))
	}
	return out, nil
}

// decodePackages reads the JSON stream `go list -json` prints.
func decodePackages(data []byte) ([]linkedPackage, error) {
	var pkgs []linkedPackage
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		var p linkedPackage
		err := dec.Decode(&p)
		if errors.Is(err, io.EOF) {
			return pkgs, nil
		}
		if err != nil {
			return nil, fmt.Errorf("decode go list output: %w", err)
		}
		pkgs = append(pkgs, p)
	}
}
