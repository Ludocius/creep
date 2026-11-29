package vendortree

import (
	"math/rand/v2"
	"os"
	"os/exec"
	"path"
	"slices"
	"strings"
	"testing"
)

// TestProofsAgreeWithGit (v0.6 tester review) is a differential test
// against git itself, skipped when git is not on PATH: on fixed repros and
// random trees, creep never proves a file git does not ignore, and with
// every pattern supported and no catch-all (either proves nothing) it
// proves exactly the untracked files git ignores. Only the root
// .gitignore is tracked; other patterns sit in info/exclude, so no
// tracked file hides an ignored tree.
func TestProofsAgreeWithGit(t *testing.T) {
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not on PATH")
	}
	cases := []gitCase{
		{ignore: "gen/*\n!gen/[[:lower:]]*.c\n", files: []string{"gen/main.c", "gen/x.o"}},
		{ignore: "gen/*\n!gen/[]a]*\n", files: []string{"gen/a.c", "gen/]x"}},
		{ignore: "gen/*\n!gen/[a-]*\n", files: []string{"gen/a.c", "gen/-x"}},
		{ignore: `x\[!` + "\n", files: []string{"x[!/a.c", "x[^/a.c", "xa/b.c"}},
		{ignore: "x/\n!x/keep.c\n", files: []string{"x/keep.c", "x/y.c"}},
	}
	rng := rand.New(rand.NewPCG(366, 380))
	for range 60 {
		cases = append(cases, randomGitCase(rng))
	}
	for _, c := range cases {
		checkAgainstGit(t, gitPath, c)
	}
}

type gitCase struct {
	ignore, exclude string
	files           []string
}

func checkAgainstGit(t *testing.T, gitPath string, c gitCase) {
	t.Helper()
	repo := t.TempDir()
	runGit(t, gitPath, repo, "init", "-q")
	writeTreeFile(t, repo, ".gitignore", c.ignore)
	writeTreeFile(t, repo, ExcludePath, c.exclude)
	for _, f := range c.files {
		writeTreeFile(t, repo, f, "x\n")
	}
	runGit(t, gitPath, repo, "add", "-f", ".gitignore")
	ignored := strings.Split(runGit(t, gitPath, repo, "ls-files", "-z", "-o", "-i", "--exclude-standard"), "\x00")
	proofs := openProofs(t, repo)
	for _, f := range c.files {
		got, byGit := proofs.Proven(f), slices.Contains(ignored, f)
		if got && !byGit || !proofs.off && got != byGit {
			t.Errorf("ignore %q exclude %q: %s proven %v, git ignores %v (cap %q)", c.ignore, c.exclude, f, got, byGit, proofs.CapExceeded())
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
	gitNames = []string{"a", "b", "ab", "a.c", "b.c", "x[", "gen", "dd", "-a", "]a"}
	gitSegs  = []string{"a", "*", "*.c", "[ab]", "[!a]*", "**", "gen", "[a-b]c", "?", "a*", "[]a]", "[a-]", "[[:lower:]]*", `x\[`, "d?"}
)

func randomGitCase(rng *rand.Rand) gitCase {
	var c gitCase
	seen := map[string]bool{}
	for range 10 {
		names := make([]string, 1+rng.IntN(3))
		for i := range names {
			names[i] = gitNames[rng.IntN(len(gitNames))]
		}
		f := path.Join(names...)
		if !seen[f] && !clashes(seen, f) {
			seen[f] = true
			c.files = append(c.files, f)
		}
	}
	c.ignore, c.exclude = randomPatterns(rng), randomPatterns(rng)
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
		segs := make([]string, 1+rng.IntN(2))
		for i := range segs {
			segs[i] = gitSegs[rng.IntN(len(gitSegs))]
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
