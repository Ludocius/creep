package main

import (
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/Ludocius/creep/internal/tools/repotree"
)

// sourceFile is one .go file and the import paths it declares.
type sourceFile struct {
	Name    string // slash path relative to the module root
	Pkg     string // import path of its directory
	Test    bool
	Imports []string
	Uses    []string // watched calls such as "os.StartProcess"; see procs.go
}

// gatewayDir is the only package allowed to touch the network (AGENTS.md
// invariant 1). It is anchored at the module root and matched exactly, so
// neither a look-alike such as internal/cli/internal/gateway nor a
// subpackage gets its exception (#746).
const gatewayDir = "internal/gateway"

// netExceptions lists the gateway subpackages that may import, or reach
// package net through, exactly the named packages. Every other import and
// reach rule holds for them.
var netExceptions = map[string][]string{
	"internal/gateway/gatewaytest":           {"net", "net/http", "net/http/httptest", "net/url"}, // a loopback test server, imported only by _test.go files
	"internal/gateway/sigstore":              {"crypto/x509"},                                     // verifies certificates offline; opens nothing (ADR 0047)
	"internal/gateway/sigstore/sigstoretest": {"crypto/x509", "net/url"},                          // forges test certificates; net/url only parses their URI SAN
}

// testOnly lists the packages only _test.go files may import.
var testOnly = []string{"internal/gateway/gatewaytest", "internal/gateway/sigstore/sigstoretest", "internal/gitindex/gitindextest"}

// execAllowed lists module-relative package trees whose shipped code may run
// other programs. Running curl or a shell is a way around the network ban.
// The gateway is not listed: checkImports exempts that one package from the
// import rules (it owns the network), and gatewayExecProblem keeps os/exec
// there to the model-command files (ADR 0014).
var execAllowed = []string{
	"internal/tools", // dev tooling run by make; the layers table keeps it out of the binary
}

// execAllowedExact lists single packages (not their subpackages) whose
// shipped code and tests may run programs.
var execAllowedExact = []string{
	"internal/scanrun", // gitleaks and osv-scanner only: fixed offline arguments, no shell, final path outside the repo (ADR 0013)
	"internal/sandbox", // the docker or podman CLI only: fixed argv builders, hardened run profile, local endpoint, final path outside the repo (ADR 0016)
}

// execAllowedInTests lists packages whose tests may run programs.
var execAllowedInTests = []string{
	"cmd/creep",           // end-to-end tests build and run the creep binary
	"internal/discover",   // the weekly differential test runs perl -c on generated Perl snippets, no shell (#614)
	"internal/state",      // the lock tests re-run the test binary as a second creep process
	"internal/vendortree", // the differential test runs git ls-files on temporary repositories (v0.6 tester review)
}

// syscallAllowed lists module-relative files that may import syscall, each
// with its reason. Files, not packages, so new socket code needs a review here.
// A "file package" entry allows that one x/sys package instead; linkcheck
// holds the names used of it to a list (ADR 0049).
var syscallAllowed = map[string]string{
	"internal/scanrun/proc_unix.go":                                  "puts a scanner in its own process group so a timeout kills its whole tree (ADR 0013)",
	"internal/cli/open_unix.go":                                      "O_NONBLOCK open so a FIFO argument cannot hang the CLI",
	"internal/cli/fifo_unix_test.go":                                 "creates a FIFO with syscall.Mkfifo",
	"internal/cli/dirlink_windows_test.go":                           "creates a junction with FSCTL_SET_REPARSE_POINT (#214)",
	"internal/calibrate/dirlink_windows_test.go":                     "creates a junction with FSCTL_SET_REPARSE_POINT for the calibrations/ dir check (#180)",
	"internal/state/open_unix.go":                                    "O_NONBLOCK open so a FIFO swapped in for a state file cannot hang creep",
	"internal/tools/benchgate/open_unix.go":                          "O_NONBLOCK open so a FIFO named as bench results cannot hang the gate",
	"internal/state/fifo_unix_test.go":                               "creates a FIFO with syscall.Mkfifo",
	"internal/state/lock_flock.go":                                   "non-blocking flock on the state directory's lock file",
	"internal/state/lock_windows.go":                                 "opens the state directory's lock file with no sharing (CreateFile), the Windows lock",
	"internal/terminal/terminal_unix.go golang.org/x/sys/unix":       "reads a terminal's width",
	"internal/terminal/terminal_windows.go golang.org/x/sys/windows": "reads a console's width and mode",
}

// collectSources parses the imports and watched calls of every .go file under fsys, including
// files excluded by build constraints, so a foo_freebsd.go cannot hide one.
func collectSources(fsys fs.FS, modPath string) ([]sourceFile, error) {
	var files []sourceFile
	fset := token.NewFileSet()
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if repotree.SkipDir(fsys, name, d) {
			return fs.SkipDir
		}
		if d.IsDir() || path.Ext(name) != ".go" {
			return nil
		}
		f, err := parseImports(fsys, fset, name)
		if err != nil {
			return err
		}
		f.Pkg = path.Join(modPath, path.Dir(name))
		files = append(files, f)
		return nil
	})
	return files, err
}

func parseImports(fsys fs.FS, fset *token.FileSet, name string) (sourceFile, error) {
	src, err := fs.ReadFile(fsys, name)
	if err != nil {
		return sourceFile{}, err
	}
	file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
	if err != nil {
		return sourceFile{}, fmt.Errorf("parse %s: %w", name, err)
	}
	f := sourceFile{Name: name, Test: strings.HasSuffix(name, "_test.go"), Uses: selectorUses(file)}
	for _, spec := range file.Imports {
		imp, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return sourceFile{}, fmt.Errorf("parse %s: import %s: %w", name, spec.Path.Value, err)
		}
		f.Imports = append(f.Imports, imp)
	}
	return f, nil
}

// checkImports reports imports that can reach the network outside the gateway.
func checkImports(modPath string, files []sourceFile) []string {
	var problems []string
	for _, f := range files {
		if f.Pkg == path.Join(modPath, gatewayDir) {
			problems = append(problems, gatewayExecProblem(f)...)
			continue
		}
		for _, imp := range f.Imports {
			if why := forbiddenImport(modPath, f, imp); why != "" {
				problems = append(problems, fmt.Sprintf("%s imports %q: %s (AGENTS.md invariant 1)", f.Name, imp, why))
			}
		}
	}
	return problems
}

// gatewayExecProblem keeps os/exec in the gateway's shipped code to the
// model-command files (command*.go, proc_*.go), so the exemption for the
// network owner is not a second exec path (#226).
func gatewayExecProblem(f sourceFile) []string {
	base := path.Base(f.Name)
	commandFile := strings.HasPrefix(base, "command") || strings.HasPrefix(base, "proc_")
	if f.Test || commandFile || !slices.Contains(f.Imports, "os/exec") {
		return nil
	}
	return []string{fmt.Sprintf("%s imports %q: the gateway runs programs only from its command files (command*.go, proc_*.go; ADR 0014)", f.Name, "os/exec")}
}

// netExcepted reports an import netExceptions allows the main-module package pkg.
func netExcepted(modPath, pkg, imp string) bool {
	return slices.Contains(netExceptions[strings.TrimPrefix(pkg, modPath+"/")], imp)
}

func forbiddenImport(modPath string, f sourceFile, imp string) string {
	switch {
	// net/netip is pure IP address value types: parsing and comparison, no I/O.
	case imp == "net/netip", netExcepted(modPath, f.Pkg, imp):
		return ""
	case !f.Test && slices.Contains(testOnly, strings.TrimPrefix(imp, modPath+"/")):
		return "a test helper; only _test.go files may import it"
	case underPath(imp, "net"), imp == "crypto/tls", imp == "log/syslog",
		underPath(imp, "golang.org/x/net"):
		return "network access lives only in " + gatewayDir
	case imp == "syscall" && syscallAllowed[f.Name] != "", syscallAllowed[f.Name+" "+imp] != "":
		return ""
	case underPath(imp, "syscall"), underPath(imp, "golang.org/x/sys"):
		return "raw system calls can open sockets"
	case imp == "C", imp == "runtime/cgo", imp == "plugin", imp == "unsafe":
		return "foreign or unchecked code can open sockets"
	case imp == "os/exec" && !execPermitted(modPath, f):
		return "running programs (curl, a shell) bypasses the network ban; add the package to execAllowed"
	case (imp == "go/build" || imp == "go/importer") && !execPermitted(modPath, f):
		return "it runs the go command, a way around the network ban; only packages that may run programs may import it"
	}
	return ""
}

func execPermitted(modPath string, f sourceFile) bool {
	for _, dir := range execAllowed {
		if underPath(f.Pkg, path.Join(modPath, dir)) {
			return true
		}
	}
	pkg := strings.TrimPrefix(f.Pkg, modPath+"/")
	return slices.Contains(execAllowedExact, pkg) || f.Test && slices.Contains(execAllowedInTests, pkg)
}
