package discover

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The differential test of the Perl line scanner against perl 5.38
// (#614) runs only where CREEP_PERL_DIFF=1, in the weekly workflow on an
// Ubuntu 24.04 runner: there a missing perl or another perl version
// fails it. Elsewhere it skips, and TestPerlCorpusReplay checks the
// scanner against the verdicts perl gave for the committed corpus.
const (
	perlDiffEnv     = "CREEP_PERL_DIFF"
	perlDiffSeedEnv = "CREEP_PERL_DIFF_SEED"   // the generator's seed; 614 when unset
	perlDiffUpdate  = "CREEP_PERL_DIFF_UPDATE" // rewrite the corpus from perl's answers
	perlDiffVersion = "v5.38."
	// perlDiffSnippets is how many snippets the seeded generator writes
	// per run; every prefix of a snippet's lines is one case.
	perlDiffSnippets = 1500
	// perlDiffUnclearMax is the share of generated cases, in percent,
	// that may leave perl's answer unclear before the generator counts
	// as broken: past it the test would check little.
	perlDiffUnclearMax = 25
)

// perlMarker is the line appended to every case. A control byte perl's
// lexer rejects in code whatever it expects next ("Unrecognized
// character"), and takes as data inside a string, regex, heredoc or POD.
const perlMarker = "\x01"

type perlVerdict uint8

const (
	perlUnclear perlVerdict = iota // perl stopped before the marker
	perlCode                       // the marker line starts in code
	perlText                       // the marker is inside a construct
)

func (v perlVerdict) String() string {
	return [...]string{"unclear", "code", "text"}[v]
}

var (
	// perlMarkerError is perl's lexer meeting the marker in code, or in
	// a sub's attribute list, which is code too.
	perlMarkerError = regexp.MustCompile(`^(Unrecognized character \\x01; marked by <-- HERE after .* at - line \d+\.|` +
		`Invalid separator character '\x01' in attribute list at - line \d+, near ".*)$`)
	// perlEOFErrors end a construct that runs to the end of the input,
	// past the marker, so they mean text. Any other error may have
	// stopped perl before it reached the marker.
	perlEOFErrors = regexp.MustCompile(`^(?:` +
		`(?:Can't find string terminator .* anywhere before EOF|` +
		`Search pattern not terminated(?: or ternary operator parsed as search pattern)?|` +
		`(?:Substitution|Transliteration) (?:pattern|replacement) not terminated|` +
		`Unterminated <> operator|Prototype not terminated|` +
		`Unterminated attribute parameter in attribute list) at - line \d+\.|` +
		`Missing right curly or square bracket at - line \d+, at end of line|` +
		`syntax error at - line \d+, at EOF|` +
		`- had compilation errors\.|Execution of - aborted due to compilation errors\.|- syntax OK)$`)
)

// judgePerl reads perl -c's stderr: the marker error means code; only
// errors at the end of the input, or none, mean text; anything else is
// unclear.
func judgePerl(stderr string) perlVerdict {
	lines := strings.Split(strings.TrimRight(stderr, "\n"), "\n")
	for _, l := range lines {
		if perlMarkerError.MatchString(l) {
			return perlCode
		}
	}
	for _, l := range lines {
		if l != "" && !perlEOFErrors.MatchString(l) {
			return perlUnclear
		}
	}
	return perlText
}

// perlForDiff returns the perl to test against, or skips.
func perlForDiff(t *testing.T) string {
	t.Helper()
	if os.Getenv(perlDiffEnv) != "1" {
		t.Skipf("set %s=1 to run the weekly differential test against perl 5.38", perlDiffEnv)
	}
	perl, err := exec.LookPath("perl")
	if err != nil {
		t.Fatalf("%s=1 but perl is not on PATH: %v", perlDiffEnv, err)
	}
	out, err := perlCommand(t.Context(), perl, "-e", "print $^V").Output()
	if err != nil || !strings.HasPrefix(string(out), perlDiffVersion) {
		t.Fatalf("perl version %q (%v), want %s*", out, err, perlDiffVersion)
	}
	return perl
}

// perlCommand runs perl with no environment, so PERL5OPT, PERL5LIB and
// the like cannot load a module into the check, and without a shell.
func perlCommand(ctx context.Context, perl string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, perl, args...)
	cmd.Env = []string{}
	return cmd
}

// perlEOFProbe follows the marker in the second run of a text verdict: it
// ends POD, every delimiter the generator writes and both heredoc names,
// then holds a byte perl rejects in code. A construct that ran to the
// end of the input ends in it and perl's answer changes; an error inside
// a string's interpolated block, which also says "before EOF" but meant
// the end of that block, stops perl before the marker and repeats
// unchanged (the #614 desync check's own false positive).
const perlEOFProbe = "=cut\n'\"`/!|,#:?=}])>\nEOF\nEOT\nA\nB\n\x02\n"

// askPerl compiles snippet and the marker line with perl -c, warnings
// off, from stdin. perl -c runs BEGIN blocks and attribute handlers, so
// only a case perlCaseSafe accepts is compiled. A text verdict counts only when
// perlEOFProbe after the marker changes perl's answer.
func askPerl(ctx context.Context, perl, snippet string) (perlVerdict, error) {
	if err := perlCaseSafe(snippet); err != nil {
		return perlUnclear, err
	}
	input := snippet + "\n" + perlMarker + "\n"
	first, err := perlCheck(ctx, perl, input)
	if err != nil {
		return perlUnclear, err
	}
	v := judgePerl(first)
	if v != perlText {
		return v, nil
	}
	second, err := perlCheck(ctx, perl, input+perlEOFProbe)
	if err != nil {
		return perlUnclear, err
	}
	if second == first {
		return perlUnclear, nil
	}
	return perlText, nil
}

// perlCheck runs perl -X -c on input and returns its stderr.
func perlCheck(ctx context.Context, perl, input string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := perlCommand(ctx, perl, "-X", "-c", "-")
	cmd.Stdin = strings.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return "", fmt.Errorf("run perl: %w", err)
	}
	return stderr.String(), nil
}

// perlCompileTime are the words a case may not hold, as perl -c can run
// code through them: BEGIN, UNITCHECK, CHECK, INIT and END blocks; use,
// no, require, do and eval; and a *_ATTRIBUTES sub, which perl calls
// when it compiles an attribute (MODIFY_CODE_ATTRIBUTES, also in package
// UNIVERSAL, #630 A2). The generator writes none of them.
var perlCompileTime = regexp.MustCompile(`\b(BEGIN|UNITCHECK|CHECK|INIT|END|use|no|require|do|eval|\w*_ATTRIBUTES)\b`)

// perlCaseSafe refuses a case holding a perlCompileTime word or the
// marker byte itself.
func perlCaseSafe(snippet string) error {
	if w := perlCompileTime.FindString(snippet); w != "" {
		return fmt.Errorf("case holds %q, which perl -c may run", w)
	}
	if strings.Contains(snippet, perlMarker) {
		return errors.New("case holds the marker byte")
	}
	return nil
}

// scannerSaysCode reports whether the scanner reads the line after
// snippet as code.
func scannerSaysCode(snippet string) bool {
	scan := newPerlScanner()
	for _, line := range strings.Split(snippet, "\n") {
		scan.next(line)
	}
	return scan.next(perlMarker)
}

// askAll asks perl about every snippet, in parallel.
func askAll(t *testing.T, perl string, snippets []string) []perlVerdict {
	t.Helper()
	out := make([]perlVerdict, len(snippets))
	errs := make([]error, len(snippets))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Go(func() {
			for i := range jobs {
				out[i], errs[i] = askPerl(t.Context(), perl, snippets[i])
			}
		})
	}
	for i := range snippets {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	return out
}

// generatedCases returns every prefix of the lines of n snippets from
// seed, each once.
func generatedCases(seed uint64, n int) []string {
	g := newPerlGen(seed)
	seen := map[string]bool{}
	var cases []string
	for range n {
		lines := strings.Split(g.snippet(), "\n")
		for k := 1; k <= len(lines); k++ {
			c := strings.Join(lines[:k], "\n")
			if !seen[c] {
				seen[c] = true
				cases = append(cases, c)
			}
		}
	}
	return cases
}

// TestPerlScannerAgreesWithPerl (#614): no line the scanner calls code
// is, for perl 5.38, inside a string, regex, quote-like body, heredoc or
// POD. It asks perl about the committed corpus, whose recorded verdicts
// must still hold, and about every prefix of perlDiffSnippets snippets
// from the seeded generator; each disagreement prints its input.
func TestPerlScannerAgreesWithPerl(t *testing.T) {
	perl := perlForDiff(t)
	corpus := readPerlCorpus(t)
	snippets := make([]string, len(corpus))
	for i, c := range corpus {
		snippets[i] = c.snippet
	}
	got := askAll(t, perl, snippets)
	for i, c := range corpus {
		if c.verdict != got[i] && os.Getenv(perlDiffUpdate) != "1" {
			t.Errorf("corpus case %q: perl now says %v, recorded %v: %s", c.name, got[i], c.verdict, strconv.Quote(c.snippet))
		}
		corpus[i].verdict = got[i]
	}
	seed := uint64(614)
	if s := os.Getenv(perlDiffSeedEnv); s != "" {
		var err error
		if seed, err = strconv.ParseUint(s, 10, 64); err != nil {
			t.Fatalf("%s: %v", perlDiffSeedEnv, err)
		}
	}
	cases := generatedCases(seed, perlDiffSnippets)
	verdicts := askAll(t, perl, cases)
	unclear := 0
	for i, c := range cases {
		switch {
		case verdicts[i] == perlUnclear:
			unclear++
		case verdicts[i] == perlText && scannerSaysCode(c):
			t.Errorf("seed %d: the scanner reads the line after this case as code, perl as text: %s", seed, strconv.Quote(c))
		}
	}
	t.Logf("seed %d: %d corpus cases, %d generated cases, %d unclear", seed, len(corpus), len(cases), unclear)
	if unclear*100 > len(cases)*perlDiffUnclearMax {
		t.Errorf("%d of %d generated cases left perl unclear, over %d%%: the generator writes code perl rejects", unclear, len(cases), perlDiffUnclearMax)
	}
	if os.Getenv(perlDiffUpdate) == "1" {
		writePerlCorpus(t, corpus, cases, verdicts)
	}
}
