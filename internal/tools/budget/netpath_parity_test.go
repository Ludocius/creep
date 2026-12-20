package main

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"strings"
	"testing"
)

// netPathRules are the device and UNC functions internal/gateway and
// internal/repofile each hold (#527): the gateway may not import repofile
// (its layer-table row), so the copies are kept identical by this test.
var netPathRules = []string{"isDeviceOrUNC", "isDriveOrVolume", "cutVerbatim", "stripVerbatim", "isSeparator"}

// TestNetPathRulesMatch (#527 review A1) fails when the gateway's and
// repofile's copies of the device and UNC rule drift apart, so a fix in one
// cannot miss the other. The broken case proves the comparison can fail.
func TestNetPathRulesMatch(t *testing.T) {
	gateway := readRepoFile(t, "internal/gateway/finalpath.go")
	repofile := readRepoFile(t, "internal/repofile/netpath.go")
	broken := strings.Replace(repofile, "`//?/`", "`//./`", 1)
	if broken == repofile {
		t.Fatal("broken fixture: repofile/netpath.go no longer spells `//?/`")
	}
	tests := []struct {
		name, other string
		wantDiff    bool
	}{
		{"repofile copy", repofile, false},
		{"broken copy", broken, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			diff, err := funcsDiffer(gateway, tt.other, netPathRules)
			if err != nil {
				t.Fatal(err)
			}
			if (diff != "") != tt.wantDiff {
				t.Errorf("differ = %q, want a difference: %v", diff, tt.wantDiff)
			}
		})
	}
}

// TestTaskkillRulesMatch (v0.13 review A2) fails when the gateway's and
// scanrun's copies of the Windows tree kill's command line and its
// SystemRoot rule drift apart (docs/architecture.md §8). Each broken case is
// the real scanrun file with one rule dropped.
func TestTaskkillRulesMatch(t *testing.T) {
	gateway := readRepoFile(t, "internal/gateway/proc_windows.go")
	scanrun := readRepoFile(t, "internal/scanrun/proc_windows.go")
	tests := []struct{ name, old, want string }{
		{"scanrun copy", "", ""},
		{"tree flag dropped", `"/T", `, "taskkillCmd"},
		{"absolute root check dropped", ` || !filepath.IsAbs(root)`, "taskkillPath"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			other := strings.Replace(scanrun, tt.old, "", 1)
			if tt.old != "" && other == scanrun {
				t.Fatalf("broken fixture: scanrun/proc_windows.go no longer holds %s", tt.old)
			}
			diff, err := funcsDiffer(gateway, other, []string{"taskkillCmd", "taskkillPath"})
			if err != nil {
				t.Fatal(err)
			}
			if diff != tt.want {
				t.Errorf("differ = %q, want %q", diff, tt.want)
			}
		})
	}
}

// funcsDiffer names the first function in names whose declaration, doc
// comment left out, prints differently in a and b, or "" when all match.
func funcsDiffer(a, b string, names []string) (string, error) {
	da, err := funcDecls(a)
	if err != nil {
		return "", err
	}
	db, err := funcDecls(b)
	if err != nil {
		return "", err
	}
	for _, name := range names {
		if da[name] == "" || db[name] == "" {
			return "", fmt.Errorf("%s: missing in one copy", name)
		}
		if da[name] != db[name] {
			return name, nil
		}
	}
	return "", nil
}

// funcDecls prints each top-level function of src without its doc
// comment; comments inside a body are dropped too, as only the code counts.
func funcDecls(src string) (map[string]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}
		fn.Doc = nil
		var buf bytes.Buffer
		if err := printer.Fprint(&buf, fset, fn); err != nil {
			return nil, err
		}
		out[fn.Name.Name] = buf.String()
	}
	return out, nil
}
