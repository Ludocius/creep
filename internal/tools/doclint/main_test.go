package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const repoRoot = "../../.."

func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, data := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// factText states creep's facts for a tree with no test apps.
func factText(t *testing.T) string {
	t.Helper()
	f := repoFacts(t)
	names := func(list []string) string { return "`" + strings.Join(list, "`, `") + "`" }
	text := "Verified with the real CLI: " + names(f.presetsWith(true)) + ". Unverified: " + names(f.presetsWith(false)) + ".\n" +
		"creep looks for " + names(f.classes) + ", plus the optional scanners' classes.\n" +
		"<!-- not-looked-for:start -->\n" + f.notLookedFor + "<!-- not-looked-for:end -->\n" +
		"Only " + names(f.pocClasses) + " have a PoC template.\n0 test apps in 0 languages\nExit codes:"
	for _, code := range sortedKeys(f.exits) {
		text += " `" + code + "` " + f.exits[code]
	}
	return text + "\n"
}

// A doc tree with a broken link exits 1; a missing root doc, an oversized
// doc or a missing ruleset exits 2, never a silent pass.
func TestRun(t *testing.T) {
	good := map[string]string{
		"README.md": "[a](AGENTS.md)\n" + factText(t), "AGENTS.md": "13 required CI jobs\n\n## Current state\n", "CONTRIBUTING.md": "",
		"SECURITY.md": "", "GOVERNANCE.md": "", "docs/architecture.md": "## 6. Maintainability matrix\n\n## 9. Fitness functions\n\n## ADR index\n",
		"docs/threat-model.md":       "```trust-boundary-packages\ninternal/gateway\n```\n\n## 4. Threats and mitigations\n",
		".github/rulesets/main.json": rulesetWith(13),
		".github/CODEOWNERS":         "* @o\n# Security-sensitive: start\n/internal/gateway/ @o\n# Security-sensitive: end\n",
		"internal/gateway/doc.go":    "package gateway\n",
	}
	tests := []struct {
		name string
		edit func(map[string]string)
		want string
		code int
	}{
		{"clean", func(map[string]string) {}, "doclint: ok", 0},
		{"broken link", func(f map[string]string) { f["docs/x.md"] = "[a](y.md)" }, `doclint: docs/x.md: link "y.md"`, 1},
		{"stale README fact", func(f map[string]string) {
			f["README.md"] = strings.Replace(f["README.md"], "0 test apps", "9 test apps", 1)
		}, "doclint: README.md:", 1},
		{"stale count", func(f map[string]string) { f["AGENTS.md"] = "12 required checks" }, `"12 required checks"`, 1},
		{"missing root doc", func(f map[string]string) { delete(f, "GOVERNANCE.md") }, "doclint: read GOVERNANCE.md", 2},
		{"oversized doc", func(f map[string]string) { f["docs/big.md"] = strings.Repeat("x", maxDocBytes+1) }, "over 1048576 bytes", 2},
		{"missing ruleset", func(f map[string]string) { delete(f, ".github/rulesets/main.json") }, "main.json", 2},
		{"unlisted trust-boundary package", func(f map[string]string) { f[".github/CODEOWNERS"] = "* @o\n" }, "needs one", 1},
		{"large package without a row", func(f map[string]string) { f["internal/big/a.go"] = strings.Repeat("var x = 1\n", largePackage+1) }, "§6 has no row for `big`", 1},
		{"no matrix section", func(f map[string]string) { f["docs/architecture.md"] = "## 9. Fitness functions\n\n## ADR index\n" }, "has no ## 6. Maintainability matrix section", 1},
		{"missing CODEOWNERS", func(f map[string]string) { delete(f, ".github/CODEOWNERS") }, "doclint: read .github/CODEOWNERS", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{}
			for k, v := range good {
				files[k] = v
			}
			tt.edit(files)
			var out bytes.Buffer
			if code := run(writeTree(t, files), "", &out); code != tt.code || !strings.Contains(out.String(), tt.want) {
				t.Errorf("run = %d, %q; want %d containing %q", code, out.String(), tt.code, tt.want)
			}
		})
	}
}

// The docs of this repository pass every check.
func TestRepoPasses(t *testing.T) {
	got, err := collect(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	assertProblems(t, got)
}

// make budget runs doclint, and so does the always-run, required docs-only
// job, since a docs-only pull request skips ci.yml's budget job.
func TestDocLintIsWired(t *testing.T) {
	files := map[string]string{
		"Makefile":                 "\tgo run ./internal/tools/doclint\n",
		".github/workflows/pr.yml": "\n        run: go run ./internal/tools/doclint\n",
	}
	for name, want := range files {
		data, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(data), "\r\n", "\n")
		if name == ".github/workflows/pr.yml" {
			_, text, _ = strings.Cut(text, "\n  docs-only:\n")
		}
		if !strings.Contains(text, want) {
			t.Errorf("%s does not run doclint", name)
		}
	}
}

// Docs are read only as plain files: a symlinked file or directory on the
// path, a directory and an oversized file are refused, and a link to a
// symlink counts as missing.
func TestReadBoundedFile(t *testing.T) {
	root := writeTree(t, map[string]string{
		"docs/a.md": "ok", "outside/secret.md": "host", "docs/big.md": strings.Repeat("x", maxDocBytes+1),
	})
	symlinks := os.Symlink(filepath.Join(root, "outside", "secret.md"), filepath.Join(root, "docs", "link.md")) == nil &&
		os.Symlink(filepath.Join(root, "outside"), filepath.Join(root, "docs", "dirlink")) == nil
	tests := []struct {
		name, file string
		wantErr    bool
		needsLinks bool
	}{
		{"regular", "docs/a.md", false, false},
		{"directory", "docs", true, false},
		{"missing", "docs/none.md", true, false},
		{"oversized", "docs/big.md", true, false},
		{"symlinked file", "docs/link.md", true, true},
		{"symlinked directory", "docs/dirlink/secret.md", true, true},
	}
	fsys := os.DirFS(root)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.needsLinks && !symlinks {
				t.Skip("symlinks need privileges on this host")
			}
			if _, err := readBoundedFile(fsys, tt.file); (err != nil) != tt.wantErr {
				t.Errorf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.needsLinks && docExists(fsys, tt.file) {
				t.Error("docExists accepts a symlink")
			}
		})
	}
}
