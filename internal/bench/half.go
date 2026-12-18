package bench

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

// The corpus sets a bench run can measure (#751, ADR 0030 amendment). The
// nightly bench and the release gate run the half, so the nightly fits the
// runner's time cap; the full corpus stays for a manual run and for the
// published numbers.
const (
	SetFull = "full"
	SetHalf = "half"
)

// Sets are the corpus sets a run may name, the default first.
func Sets() []string { return []string{SetFull, SetHalf} }

// halfIDs is the fixed half of the corpus, sorted: the one place it is
// defined. It is stratified by hand, not drawn, so it never changes with a
// seed or a clock. TestHalfIsStratified checks the rules: half the cases of
// each stratum (real-fix, safe-only, written for the bench) and of each
// class, rounded either way; a vulnerable twin for every class the corpus
// plants one for; every language. Changing the list changes the half's
// digest, so the gate's baseline must be set again.
var halfIDs = []string{
	"cs-path-report-download",
	"go-sqli-sprintf",
	"go-ssrf-pipeline-spec",
	"java-path-resolve",
	"js-code-formula-function",
	"js-safe-path-allowlist",
	"php-sqli-bolt-sprintf",
	"php-sqli-concat",
	"py-idor-course-view",
	"py-safe-cmd-argv",
	"py-template-jinja",
	"ruby-cmd-backtick",
	"ruby-deser-jmespath-literal",
	"ruby-ssrf-nethttp",
	"ts-nosql-chat-session",
}

// Select returns the cases of set, in corpus order. A half ID the corpus
// lacks fails, so a renamed case cannot shrink the half silently.
func Select(cases []Case, set string) ([]Case, error) {
	switch set {
	case SetFull:
		return cases, nil
	case SetHalf:
		return selectIDs(cases, halfIDs)
	}
	return nil, fmt.Errorf("corpus set %q: want one of %s", set, strings.Join(Sets(), ", "))
}

func selectIDs(cases []Case, ids []string) ([]Case, error) {
	var out []Case
	for _, c := range cases {
		if slices.Contains(ids, c.ID) {
			out = append(out, c)
		}
	}
	if len(out) != len(ids) {
		return nil, fmt.Errorf("corpus set %s: %d of its %d cases are in the corpus", SetHalf, len(out), len(ids))
	}
	return out, nil
}

// SetDigest is the SHA-256 of the files of set's cases, by path, as Digest
// computes it for the full corpus, so results name exactly the cases they
// measured and a baseline compares only with a run of the same set.
func SetDigest(set string) (string, error) {
	switch set {
	case SetFull:
		return Digest()
	case SetHalf:
		return digestOf(func(id string) bool { return slices.Contains(halfIDs, id) })
	}
	return "", fmt.Errorf("corpus set %q: want one of %s", set, strings.Join(Sets(), ", "))
}

// digestOf hashes every corpus file of the cases keep accepts.
func digestOf(keep func(id string) bool) (string, error) {
	h := sha256.New()
	err := fs.WalkDir(corpusFS, "corpus", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !keep(caseOf(p)) {
			return err
		}
		data, err := corpusFS.ReadFile(p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%s\x00%d\x00", p, len(data))
		h.Write(data)
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("bench corpus digest: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// caseOf is the case ID of a corpus path, corpus/<id>/<file>.
func caseOf(p string) string {
	parts := strings.SplitN(p, "/", 3)
	if len(parts) < 3 {
		return ""
	}
	return parts[1]
}
