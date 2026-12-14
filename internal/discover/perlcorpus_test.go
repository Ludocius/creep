package discover

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// perlCorpusFile holds the cases perl 5.38 has judged (#614): written
// cases first, then generated ones, one per line as
// "verdict<TAB>name<TAB>Go-quoted snippet". The marker line is not
// stored. CREEP_PERL_DIFF=1 CREEP_PERL_DIFF_UPDATE=1 rewrites the
// verdicts and the generated cases from perl's answers.
var perlCorpusFile = filepath.Join("testdata", "perlscan", "corpus.txt")

const (
	perlCorpusGenPrefix = "gen "
	perlCorpusSeed      = 614
	// perlCorpusGenerated is how many generated cases the corpus keeps.
	perlCorpusGenerated = 400
)

type perlCase struct {
	name, snippet string
	verdict       perlVerdict
}

func parsePerlVerdict(s string) (perlVerdict, bool) {
	switch s {
	case "code":
		return perlCode, true
	case "text":
		return perlText, true
	case "?": // a new written case, before its first update
		return perlUnclear, true
	}
	return perlUnclear, false
}

// parsePerlCorpus reads the corpus format; blank lines and lines
// starting with "#" are comments.
func parsePerlCorpus(data string) ([]perlCase, error) {
	var cases []perlCase
	seen := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := sc.Text()
		if line == "" || line[0] == '#' {
			continue
		}
		fields := strings.SplitN(line, "\t", 3)
		if len(fields) != 3 {
			return nil, fmt.Errorf("line %d: want verdict, name and snippet", n)
		}
		v, ok := parsePerlVerdict(fields[0])
		if !ok {
			return nil, fmt.Errorf("line %d: unknown verdict %q", n, fields[0])
		}
		snippet, err := strconv.Unquote(fields[2])
		if err != nil {
			return nil, fmt.Errorf("line %d: snippet: %w", n, err)
		}
		if err := perlCaseSafe(snippet); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		if seen[fields[1]] {
			return nil, fmt.Errorf("line %d: duplicate name %q", n, fields[1])
		}
		seen[fields[1]] = true
		cases = append(cases, perlCase{fields[1], snippet, v})
	}
	return cases, sc.Err()
}

func readPerlCorpus(t *testing.T) []perlCase {
	t.Helper()
	data, err := os.ReadFile(perlCorpusFile)
	if err != nil {
		t.Fatal(err)
	}
	cases, err := parsePerlCorpus(string(data))
	if err != nil {
		t.Fatalf("%s: %v", perlCorpusFile, err)
	}
	return cases
}

const perlCorpusHeader = `# Perl line scanner corpus (#614): perl 5.38's verdict on the line after
# each snippet, "code" or "text". Written by TestPerlScannerAgreesWithPerl
# with CREEP_PERL_DIFF=1 CREEP_PERL_DIFF_UPDATE=1; edit only the written
# cases above the generated ones (a new one takes "?" as its verdict).
`

// writePerlCorpus rewrites the corpus: the written cases with perl's
// new verdicts, then the first conclusive generated cases of the
// corpus seed.
func writePerlCorpus(t *testing.T, corpus []perlCase, gen []string, verdicts []perlVerdict) {
	t.Helper()
	if os.Getenv(perlDiffSeedEnv) != "" {
		t.Fatalf("update the corpus with the default seed, %s unset", perlDiffSeedEnv)
	}
	var b strings.Builder
	b.WriteString(perlCorpusHeader)
	for _, c := range corpus {
		if strings.HasPrefix(c.name, perlCorpusGenPrefix) {
			continue
		}
		if c.verdict == perlUnclear {
			t.Errorf("written case %q leaves perl unclear: %s", c.name, strconv.Quote(c.snippet))
		}
		fmt.Fprintf(&b, "%v\t%s\t%s\n", c.verdict, c.name, strconv.Quote(c.snippet))
	}
	if t.Failed() {
		t.FailNow()
	}
	kept := 0
	for i, c := range gen {
		if kept == perlCorpusGenerated {
			break
		}
		if verdicts[i] != perlUnclear {
			fmt.Fprintf(&b, "%v\t%s%d %d\t%s\n", verdicts[i], perlCorpusGenPrefix, perlCorpusSeed, i, strconv.Quote(c))
			kept++
		}
	}
	if err := os.WriteFile(perlCorpusFile, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestPerlCorpusReplay (#614) replays the committed corpus without
// perl: no line after a case perl reads as text is code to the scanner.
// The corpus holds perl's verdict on each case, every generated case
// the seed wrote and the #613 A1 heredoc inside an interpolated string.
func TestPerlCorpusReplay(t *testing.T) {
	cases := readPerlCorpus(t)
	generated := 0
	for _, c := range cases {
		if strings.HasPrefix(c.name, perlCorpusGenPrefix) {
			generated++
		}
		switch {
		case c.verdict == perlUnclear:
			t.Errorf("case %q has no perl verdict: run the update", c.name)
		case c.verdict == perlText && scannerSaysCode(c.snippet):
			t.Errorf("case %q: the scanner reads the next line as code, perl 5.38 as text: %s", c.name, strconv.Quote(c.snippet))
		}
	}
	if generated != perlCorpusGenerated {
		t.Errorf("corpus holds %d generated cases, want %d", generated, perlCorpusGenerated)
	}
	byName := map[string]perlCase{}
	for _, c := range cases {
		byName[c.name] = c
	}
	// #613 A1: perl takes the body of a heredoc inside an interpolated
	// block from the lines after the string.
	required := []struct {
		name, snippet string
		verdict       perlVerdict
	}{
		{"A1 heredoc in interpolated block", "my $x = \"@{[ <<EOF ]}\";", perlText},
		{"A1 heredoc in interpolated block, body", "my $x = \"@{[ <<EOF ]}\";\n'", perlText},
		{"A1 heredoc in interpolated block, after", "my $x = \"@{[ <<EOF ]}\";\n'\nEOF", perlCode},
		{"A1 heredoc in scalar reference", "my $x = \"${\\ <<EOF}\";", perlText},
		{"A1 heredoc in scalar reference, after", "my $x = \"${\\ <<EOF}\";\n'\nEOF", perlCode},
	}
	for _, r := range required {
		c, ok := byName[r.name]
		if !ok || c.snippet != r.snippet || c.verdict != r.verdict {
			t.Errorf("corpus case %q = %q %v, want %q %v", r.name, c.snippet, c.verdict, r.snippet, r.verdict)
		}
	}
}

// TestParsePerlCorpus: a malformed corpus, or a case perl -c could run
// code for, is refused rather than skipped.
func TestParsePerlCorpus(t *testing.T) {
	tests := []struct {
		name, data, wantErr string
		want                int
	}{
		{"cases and comments", "# c\n\ncode\ta\t\"1;\"\ntext\tb\t\"q{\"\n?\tc\t\"x\"\n", "", 3},
		{"missing field", "code\ta\n", "want verdict", 0},
		{"unknown verdict", "maybe\ta\t\"1;\"\n", "unknown verdict", 0},
		{"unquoted snippet", "code\ta\t1;\n", "snippet", 0},
		{"duplicate name", "code\ta\t\"1;\"\ntext\ta\t\"2;\"\n", "duplicate", 0},
		{"BEGIN block", "code\ta\t\"BEGIN { 1 }\"\n", "BEGIN", 0},
		{"use", "code\ta\t\"use POSIX;\"\n", "use", 0},
		{"require across lines", "code\ta\t\"1;\\nrequire x;\"\n", "require", 0},
		{"marker byte", "code\ta\t\"\\x01\"\n", "marker", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parsePerlCorpus(tt.data)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || len(got) != tt.want {
				t.Fatalf("got %d cases, %v; want %d", len(got), err, tt.want)
			}
		})
	}
}
