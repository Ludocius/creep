package vendortree

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestProofsAgreeWithGit (v0.6 tester reviews) is a differential test
// against git itself, skipped when git is not on PATH outside CI (in CI
// it fails instead): 3,000 trees from a fixed seed (gitTrees), each a directory with its own
// tracked .gitignore of patterns from creep's grammar and a stream of
// patterns outside it, plus the testers' repros. creep never proves a
// file git does not ignore, and where it proves anything at all (every
// pattern supported) it proves exactly the untracked files git ignores.
func TestProofsAgreeWithGit(t *testing.T) {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		// In CI a missing git would silently drop the only check against
		// git's own matcher, so there it fails instead of skipping.
		if os.Getenv("CI") != "" {
			t.Fatal("git not on PATH in CI")
		}
		t.Skip("git not on PATH")
	}
	cases := []gitCase{
		{"gen/*\n!gen/[[:lower:]]*.c\n", []string{"gen/main.c", "gen/x.o"}},
		{"gen/*\n!gen/[]a]*\n", []string{"gen/a.c", "gen/]x"}},
		{"gen/*\n!gen/[a-]*\n", []string{"gen/a.c", "gen/-x"}},
		{`x\[!` + "\n", []string{"x[!/a.c", "x[^/a.c", "xa/b.c"}},
		{"gen/\n!/[g-a]en/\n", []string{"gen/x.c"}},
		{"vendor/\n!/lib**\n", []string{"lib/vendor/x.c", "lib/a.c"}},
		{"x/\n!x/keep.c\n", []string{"x/keep.c", "x/y.c"}},
	}
	rng := rand.New(rand.NewPCG(366, 386))
	for len(cases) < gitTrees() {
		cases = append(cases, randomGitCase(rng))
	}
	for batch := range slices.Chunk(cases, 100) {
		checkAgainstGit(t, gitPath, batch)
	}
}

// gitTrees is 3,000 trees, or 300 on Windows, where writing the files
// takes ten times as long, and under -short.
func gitTrees() int {
	if runtime.GOOS == "windows" || testing.Short() {
		return 300
	}
	return 3000
}

// gitCase is one tree: the patterns of its .gitignore and its files.
type gitCase struct {
	ignore string
	files  []string
}

// checkAgainstGit lays each case out in its own directory of one
// repository, asks git once which untracked files it ignores, and checks
// each case with a fresh Proofs, so a pattern outside the grammar in one
// case leaves the others proven.
func checkAgainstGit(t *testing.T, gitPath string, batch []gitCase) {
	t.Helper()
	repo := t.TempDir()
	runGit(t, gitPath, repo, "init", "-q")
	for i, c := range batch {
		writeTreeFile(t, repo, fmt.Sprintf("c%d/.gitignore", i), c.ignore)
		for _, f := range c.files {
			writeTreeFile(t, repo, fmt.Sprintf("c%d/%s", i, f), "x\n")
		}
	}
	runGit(t, gitPath, repo, "add", "-f", "--", ":(glob)c*/.gitignore")
	ignored := strings.Split(runGit(t, gitPath, repo, "ls-files", "-z", "-o", "-i", "--exclude-standard"), "\x00")
	for i, c := range batch {
		proofs := openProofs(t, repo)
		for _, f := range c.files {
			rel := fmt.Sprintf("c%d/%s", i, f)
			got, byGit := proofs.Proven(rel), slices.Contains(ignored, rel)
			if got && !byGit || !proofs.off && got != byGit {
				t.Errorf("patterns %q: %s proven %v, git ignores %v (not proven: %q)", c.ignore, f, got, byGit, proofs.CapExceeded())
			}
		}
	}
}

// runGit runs git in repo with no system or global configuration, so the
// machine's excludes and case folding do not change the answer.
func runGit(t *testing.T, gitPath, repo string, args ...string) string {
	t.Helper()
	cmd := exec.Command(gitPath, append([]string{"-c", "core.ignorecase=false", "-c", "core.excludesFile="}, args...)...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

var (
	gitNames = []string{"a", "b", "ab", "g", "gen", "lib", "a.c", "b.c", "-a", "]a", "x[", "dd", "a b"}
	// gitSegs is creep's grammar: literal names, "*" and "?" within a
	// name, classes of plain characters and ascending ranges, and "**" as
	// a whole name.
	gitSegs = []string{"a", "gen", "lib", "*", "*.c", "a*", "?", "d?", "[ab]", "[!a]*", "[^b]", "[a-c]", "[a-z0-9]*", "[A-Z]", "**"}
	// gitOdd is outside the grammar: creep must prove nothing from it.
	gitOdd = []string{"[g-a]en", "lib**", "**b", "a**", "[]a]", "[a-]", "[-a]", "[[:lower:]]*", `x\[`, `\*`, "a]", "[Z-a]", "[a-c-e]", "[!]a]", "[bad", `a\`}
)

func randomGitCase(rng *rand.Rand) gitCase {
	c := gitCase{ignore: randomPatterns(rng)}
	seen := map[string]bool{}
	for range 1 + rng.IntN(8) {
		names := make([]string, 1+rng.IntN(3))
		for i := range names {
			names[i] = gitNames[rng.IntN(len(gitNames))]
		}
		if f := path.Join(names...); !seen[f] && !clashes(seen, f) {
			seen[f] = true
			c.files = append(c.files, f)
		}
	}
	return c
}

// clashes reports whether f is a file where another is a directory, or
// the reverse.
func clashes(seen map[string]bool, f string) bool {
	for g := range seen {
		if strings.HasPrefix(g, f+"/") || strings.HasPrefix(f, g+"/") {
			return true
		}
	}
	return false
}

func randomPatterns(rng *rand.Rand) string {
	var lines []string
	for range 1 + rng.IntN(4) {
		segs := make([]string, 1+rng.IntN(3))
		for i := range segs {
			segs[i] = gitSegs[rng.IntN(len(gitSegs))]
			if rng.IntN(12) == 0 {
				segs[i] = gitOdd[rng.IntN(len(gitOdd))]
			}
		}
		p := strings.Join(segs, "/")
		if rng.IntN(3) == 0 {
			p = "/" + p
		}
		if rng.IntN(3) == 0 {
			p += "/"
		}
		if rng.IntN(3) == 0 {
			p = "!" + p
		}
		lines = append(lines, p)
	}
	return strings.Join(lines, "\n") + "\n"
}
