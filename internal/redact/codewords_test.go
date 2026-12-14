package redact

import (
	"bufio"
	"bytes"
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"testing"
)

var updateWords = flag.Bool("update-words", false, "rewrite codewords.txt from the Go standard library sources")

// minWordFiles is how many standard library files must hold a word for
// commonWordsFile to keep it.
const minWordFiles = 20

// letterRunRe is a run of ASCII letters, the text buildCommonWords splits.
var letterRunRe = regexp.MustCompile(`[A-Za-z]+`)

// The common words file is data codeLike trusts: lowercase words of three
// letters or more that wordLike accepts and that name no secret, sorted
// and unique, so a bad edit cannot add a token, an empty word or a
// credential word. With the toolchain go.mod pins, it must also be exactly
// what buildCommonWords derives from that toolchain's sources; with
// -update-words it is rewritten from them. Walking those sources takes
// 15 to 47 s, so -short skips only that comparison; CI runs the tests
// without -short (TESTFLAGS in ci.yml, test-shard.sh), so it compares.
func TestCommonWordsFile(t *testing.T) {
	t.Parallel()
	if *updateWords {
		built, err := buildCommonWords(pinnedStdlib(t))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("codewords.txt", built, 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	words := strings.Fields(commonWordsFile)
	if len(words) < 1000 || len(commonWords) != len(words) {
		t.Fatalf("codewords.txt holds %d words, %d distinct", len(words), len(commonWords))
	}
	for i, w := range words {
		if len(w) < 3 || strings.ToLower(w) != w || !wordLike(w) || excludedWord(w) || i > 0 && words[i-1] >= w {
			t.Errorf("codewords.txt word %d: %q is not a sorted lowercase word outside secretWords", i+1, w)
		}
	}
	if testing.Short() {
		t.Skip("-short: not comparing with the standard library sources")
	}
	if raceEnabled {
		// Reading the standard library under -race costs minutes and finds no
		// race: redact starts no goroutine. The test job without -race
		// compares on every PR (#607).
		t.Skip("-race: not comparing with the standard library sources")
	}
	src := pinnedStdlib(t)
	built, err := buildCommonWords(src)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(built, []byte(strings.ReplaceAll(commonWordsFile, "\r\n", "\n"))) {
		t.Errorf("codewords.txt differs from the words of %s; run go test ./internal/redact -run TestCommonWordsFile -update-words", src)
	}
}

// pinnedStdlib returns the standard library sources of the running
// toolchain, or skips when it is not the one go.mod pins or has no
// sources, since another release holds other words.
func pinnedStdlib(t *testing.T) string {
	t.Helper()
	want, err := modToolchain(filepath.Join("..", "..", "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.Version() != want {
		t.Skipf("toolchain %s, go.mod pins %s", runtime.Version(), want)
	}
	src := filepath.Join(runtime.GOROOT(), "src") //nolint:staticcheck // SA1019: the sources of the running toolchain are the input
	if _, err := os.Stat(filepath.Join(src, "strings")); err != nil {
		t.Skipf("no standard library sources: %v", err)
	}
	return src
}

// modToolchain returns the toolchain line of a go.mod file (go1.27.5).
func modToolchain(path string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // G304: the repository's own go.mod
	if err != nil {
		return "", err
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		if v, ok := strings.CutPrefix(strings.TrimSpace(sc.Text()), "toolchain "); ok {
			return strings.TrimSpace(v), nil
		}
	}
	return "", os.ErrNotExist
}

// buildCommonWords derives codewords.txt from the .go files under src,
// skipping any path holding "testdata", by the rule commonWordsFile states.
func buildCommonWords(src string) ([]byte, error) {
	files := map[string]int{}
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.Contains(p, "testdata") {
			return err
		}
		data, err := os.ReadFile(p) //nolint:gosec // G304: walking the toolchain's own sources
		if err != nil {
			return err
		}
		for w := range fileWords(data) {
			files[w]++
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var keep []string
	for w, n := range files {
		if n >= minWordFiles && wordLike(w) && !excludedWord(w) {
			keep = append(keep, w)
		}
	}
	sort.Strings(keep)
	return []byte(strings.Join(keep, "\n") + "\n"), nil
}

// fileWords returns the distinct lowercase words of three letters or more
// in one file's runs of letters (identifierWords).
func fileWords(data []byte) map[string]bool {
	seen := map[string]bool{}
	for _, run := range letterRunRe.FindAllString(string(data), -1) {
		for _, w := range identifierWords(run) {
			if len(w) >= 3 {
				seen[strings.ToLower(w)] = true
			}
		}
	}
	return seen
}
