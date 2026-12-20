package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestNetImportFailsBudget runs the import step of `make budget` over a
// throwaway module: a package that imports net/http, or any network package,
// outside internal/gateway must fail, whether the import sits in shipped code,
// an in-package test, an external _test package or dev tooling. A gateway
// subpackage such as sigstore is outside it (#746).
func TestNetImportFailsBudget(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		file string
		body string
		want string // substring of the single problem; "" means allowed
	}{
		{"net/http in a package", "internal/probe/p.go", "package probe\nimport _ \"net/http\"\n", `internal/probe/p.go imports "net/http"`},
		{"net/http in a test", "internal/probe/p_test.go", "package probe\nimport _ \"net/http\"\n", `p_test.go imports "net/http"`},
		{"httptest in an external test", "internal/probe/x_test.go", "package probe_test\nimport _ \"net/http/httptest\"\n", `x_test.go imports "net/http/httptest"`},
		{"net/http in dev tooling", "internal/tools/fetch/f.go", "package fetch\nimport _ \"net/http\"\n", `internal/tools/fetch/f.go imports "net/http"`},
		{"net/http in cmd", "cmd/creep/main.go", "package main\nimport _ \"net/http\"\nfunc main() {}\n", `cmd/creep/main.go imports "net/http"`},
		{"net", "internal/probe/p.go", "package probe\nimport _ \"net\"\n", "network access"},
		{"net/rpc", "internal/probe/p.go", "package probe\nimport _ \"net/rpc\"\n", "network access"},
		{"net/smtp", "internal/probe/p.go", "package probe\nimport _ \"net/smtp\"\n", "network access"},
		{"crypto/tls", "internal/probe/p.go", "package probe\nimport _ \"crypto/tls\"\n", "network access"},
		{"gateway may use net/http", "internal/gateway/g.go", "package gateway\nimport _ \"net/http\"\n", ""},
		{"gateway tests may use httptest", "internal/gateway/g_test.go", "package gateway\nimport _ \"net/http/httptest\"\n", ""},
		{"sigstore may use crypto/x509", "internal/gateway/sigstore/v.go", "package sigstore\nimport _ \"crypto/x509\"\n", ""},
		{"net in sigstore", "internal/gateway/sigstore/v.go", "package sigstore\nimport _ \"net\"\n", "network access"},
		{"net/http in sigstore", "internal/gateway/sigstore/v.go", "package sigstore\nimport _ \"net/http\"\n", "network access"},
		{"net/http in a sigstore test", "internal/gateway/sigstore/v_test.go", "package sigstore\nimport _ \"net/http\"\n", "network access"},
		{"net/url in sigstore", "internal/gateway/sigstore/v.go", "package sigstore\nimport _ \"net/url\"\n", "network access"},
		{"crypto/tls in sigstore", "internal/gateway/sigstore/v.go", "package sigstore\nimport _ \"crypto/tls\"\n", "network access"},
		{"syscall in sigstore", "internal/gateway/sigstore/v.go", "package sigstore\nimport _ \"syscall\"\n", "raw system calls"},
		{"x/sys in sigstore", "internal/gateway/sigstore/v.go", "package sigstore\nimport _ \"golang.org/x/sys/unix\"\n", "raw system calls"},
		{"os/exec in sigstore", "internal/gateway/sigstore/command.go", "package sigstore\nimport _ \"os/exec\"\n", "running programs"},
		{"gatewaytest in shipped code", "internal/cli/c.go", "package cli\nimport _ \"example.com/m/internal/gateway/gatewaytest\"\n", "only _test.go files may import it"},
		{"gatewaytest in a test", "internal/cli/c_test.go", "package cli\nimport _ \"example.com/m/internal/gateway/gatewaytest\"\n", ""},
		{"sigstoretest in shipped code", "internal/selfupdate/u.go", "package selfupdate\nimport _ \"example.com/m/internal/gateway/sigstore/sigstoretest\"\n", "only _test.go files may import it"},
		{"sigstoretest in a test", "internal/selfupdate/u_test.go", "package selfupdate\nimport _ \"example.com/m/internal/gateway/sigstore/sigstoretest\"\n", ""},
		{"gitindextest in shipped code", "internal/vendortree/v.go", "package vendortree\nimport _ \"example.com/m/internal/gitindex/gitindextest\"\n", "only _test.go files may import it"},
		{"gitindextest in a test", "internal/vendortree/v_test.go", "package vendortree\nimport _ \"example.com/m/internal/gitindex/gitindextest\"\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := writeTree(t, map[string]string{
				"go.mod": "module example.com/m\n\ngo 1.24\n",
				tt.file:  tt.body,
			})
			got, err := importProblems(config{root: root})
			if err != nil {
				t.Fatal(err)
			}
			assertOneProblem(t, got, tt.want)
		})
	}
}

// TestMakeCheckRunsBudget pins the wiring the tests rely on: `make check`
// depends on the budget target, which runs this tool, and on tidy, through
// the static checks it splits across the CI shards (STATIC_1, STATIC_2;
// TestStaticChecksRunOnce).
func TestMakeCheckRunsBudget(t *testing.T) {
	data, err := os.ReadFile("../../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	static := strings.Fields(makeVar(t, string(data), "STATIC_1") + " " + makeVar(t, string(data), "STATIC_2"))
	checkRunsStatic := regexp.MustCompile(`(?m)^check: \$\(STATIC_1\) \$\(STATIC_2\) `).Match(data)
	if !checkRunsStatic || !slices.Contains(static, "budget") {
		t.Error("Makefile: check does not depend on budget")
	}
	if !regexp.MustCompile(`(?m)^budget:\r?\n\tgo run \./internal/tools/budget\r?\n\tgo run \./internal/tools/linkcheck\s*$`).Match(data) {
		t.Error("Makefile: budget does not run ./internal/tools/budget, then ./internal/tools/linkcheck (ADR 0027)")
	}
	// directModules trusts go.mod's // indirect marks only because tidy -diff checks them.
	if !checkRunsStatic || !slices.Contains(static, "tidy") || !regexp.MustCompile(`(?m)^tidy:\r?\n\tgo mod tidy -diff\s*$`).Match(data) {
		t.Error("Makefile: check does not run go mod tidy -diff")
	}
}
