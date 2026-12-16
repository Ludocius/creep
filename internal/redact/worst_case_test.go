package redact

import (
	"slices"
	"strings"
	"testing"
)

// gateLines open the context gate of every patternDetector (#609): a URL
// with "://", a password key, an AWS access key id, a credential subscript,
// a comparison, a credential lookup, a concatenation, an escaped quote, a
// heredoc, an auth scheme after a quote (#627), a concatenation
// continued on the next line, and encoded separators, which run the
// URL-shaped rules again on the decoded text (encodedRules). Without them
// the worst case on MaxFileBytes measured the vendored rules only.
func gateLines() string {
	return strings.Join([]string{
		`dsn = "postgres://user:pw@db.example"`,
		`password = "a\"b"`,
		`id = "AKIA` + strings.Repeat("Q", 16) + `"`,
		`auth["api_token"] = "a" + "b"`,
		`if token == other {`,
		`key = os.getenv("API_TOKEN")`,
		`body = <<EOF`,
		`header = "Bearer abc"`,
		`token = "a" +`,
		`    "b"`,
		`url = "https:\/\/x%2Fy&#x2F;z"`,
	}, "\n") + "\n"
}

// worstCaseHead wakes every rule (keywordLines) and opens every detector
// gate (gateLines).
func worstCaseHead(tb testing.TB) string {
	return keywordLines(tb) + gateLines()
}

// worstCaseFiles are the inputs of BenchmarkFileEveryKeyword: a file at the
// cap that wakes every rule and opens every gate, padded with word runs
// that each end in an encoded separator, in short lines and in the
// alternating long lines of #102, each also with a format character, which
// takes both passes of withoutFormat (#70).
func worstCaseFiles(tb testing.TB) map[string]string {
	head := worstCaseHead(tb)
	short := head + encodedLines(MaxFileBytes-len(head), 100)
	long := head + encodedLines(MaxFileBytes-len(head), 1000, 21379)
	return map[string]string{
		"short lines":              short,
		"long lines":               long,
		"short lines, format char": withFormatChar(short),
		"long lines, format char":  withFormatChar(long),
	}
}

// slowKeywordLines holds the keywords of the rules whose regex has no
// literal prefix, one rule per line: regexp cannot skip to a prefix, so
// they cost the most per pass-byte (a keyword prefix such as
// [\w.-]{0,50}? starts a match at every word byte).
func slowKeywordLines(tb testing.TB) string {
	var b strings.Builder
	for _, rule := range newRedactor(tb).rules {
		if prefix, _ := rule.re.LiteralPrefix(); prefix == "" && len(rule.keywords) > 0 {
			b.WriteString(strings.Join(rule.keywords, " ") + "\n")
		}
	}
	return b.String()
}

// budgetFiles are the costliest admitted shapes measured (#673; not a
// proven bound): the shapes of worstCaseFiles with only the slow rules'
// keywords, and lines packed with the literal prefixes of the weight-1
// rules under every keyword (v0.11 release pentest P2), so each prefixed
// regex starts a match at every prefix instead of skipping to the next.
// Each is cut to the longest that fits MaxFileWork. Counting the work picks
// the length, so no clock is read.
func budgetFiles(tb testing.TB) map[string]string {
	r := newRedactor(tb)
	slow := slowKeywordLines(tb) + gateLines()
	words := func(sizes ...int) func(int) string {
		return func(n int) string { return encodedLines(n, sizes...) }
	}
	prefixes := literalPrefixes(r)
	shapes := map[string]struct {
		head   string
		fill   func(n int) string
		format bool
	}{
		"short lines":              {head: slow, fill: words(100)},
		"long lines":               {head: slow, fill: words(1000, 21379)},
		"short lines, format char": {head: slow, fill: words(100), format: true},
		"long lines, format char":  {head: slow, fill: words(1000, 21379), format: true},
		"prefixed rules' literals": {head: worstCaseHead(tb), fill: func(n int) string { return prefixLines(n, prefixes) }},
	}
	out := map[string]string{}
	for name, s := range shapes {
		build := func(n int) string {
			text := s.head + s.fill(n-len(s.head))
			if s.format {
				text = withFormatChar(text)
			}
			return text
		}
		lo, hi := len(s.head)+1, MaxFileBytes
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if r.fileWork(build(mid)) <= MaxFileWork {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		out[name] = build(lo)
	}
	return out
}

// literalPrefixes returns the distinct literal prefixes of the rules whose
// regex has one, the rules regexWeight counts as 1.
func literalPrefixes(r *Redactor) []string {
	var out []string
	for _, rule := range r.rules {
		if prefix, _ := rule.re.LiteralPrefix(); prefix != "" && !slices.Contains(out, prefix) {
			out = append(out, prefix)
		}
	}
	return out
}

// prefixLines is n bytes of lines of about 100 bytes, each the prefixes
// joined by blanks and ending in "%2F", so the encoded pass runs on every
// chunk too.
func prefixLines(n int, prefixes []string) string {
	var b, line strings.Builder
	for i := 0; b.Len() < n; i++ {
		line.WriteString(prefixes[i%len(prefixes)] + " ")
		if line.Len() >= 100 {
			b.WriteString(line.String() + "%2F\n")
			line.Reset()
		}
	}
	return b.String()[:n]
}

// encodedLines is wordLines with every line ending in "%2F". File gates the
// encoded pass on the whole file but runs it only on a chunk that holds an
// encoded separator itself (findEncoded), so without one in every line the
// pass would run on the first chunk alone (#647).
func encodedLines(n int, sizes ...int) string {
	return strings.ReplaceAll(wordLines(n, sizes...), "aaa\n", "%2F\n")
}

// chunksWithoutEncoded returns the indexes of text's File chunks that hold
// no encoded separator, on which the encoded pass does not run.
func chunksWithoutEncoded(text string) []int {
	var out []int
	for i, c := range chunkBounds(text) {
		if !hasEncodedSeparator(text[c.start:c.end]) {
			out = append(out, i)
		}
	}
	return out
}

// closedGates returns the gated detectors text does not wake, named by
// label and gate.
func closedGates(text string) []string {
	var closed []string
	for _, d := range slices.Concat(patternDetectorLists...) {
		if !d.applies(text) {
			closed = append(closed, d.label+" "+d.when.String())
		}
	}
	return closed
}

// The documented worst case must run every detector, or the figure on
// MaxFileBytes understates it (#609). The detectors are those gated()
// chooses from (patternDetectorLists), so a new detector, gate or list is
// covered without editing this test, and so are gated()'s other two gates:
// every rule's keywords and the URL-shaped rules' encoded separators. The
// keyword lines alone show the check has teeth.
func TestWorstCaseOpensEveryGate(t *testing.T) {
	t.Parallel()
	r := newRedactor(t)
	cases := map[string]struct {
		text     string
		wantOpen bool
	}{
		"keyword lines alone": {text: keywordLines(t), wantOpen: false},
		"gate lines alone":    {text: gateLines(), wantOpen: true},
	}
	for name, text := range worstCaseFiles(t) {
		cases["benchmark "+name] = struct {
			text     string
			wantOpen bool
		}{text: text, wantOpen: true}
	}
	total := len(slices.Concat(patternDetectorLists...))
	urlShaped := 0
	for _, rule := range r.rules {
		if rule.urlShaped {
			urlShaped++
		}
	}
	for name, tc := range cases {
		closed := closedGates(tc.text)
		if !tc.wantOpen {
			if len(closed) == 0 {
				t.Errorf("%s: opens every gate, so it cannot show a closed one", name)
			}
			continue
		}
		if len(closed) > 0 {
			t.Errorf("%s: closed gates %q", name, closed)
		}
		set := r.gated(tc.text)
		if got := len(set.patterns); got != total {
			t.Errorf("%s: gated() runs %d pattern detectors, want all %d", name, got, total)
		}
		if name == "gate lines alone" {
			continue
		}
		if len(set.rules) != len(r.rules) {
			t.Errorf("%s: wakes %d of %d rules", name, len(set.rules), len(r.rules))
		}
		if len(set.encoded) != urlShaped {
			t.Errorf("%s: wakes %d of %d URL-shaped rules on encoded separators", name, len(set.encoded), urlShaped)
		}
		if missing := chunksWithoutEncoded(tc.text); len(missing) > 0 {
			t.Errorf("%s: the encoded pass skips chunks %v", name, missing)
		}
	}
}

// The encoded pass runs per chunk (findEncoded), so the worst case needs an
// encoded separator in every chunk, not only in its head (#647). The same
// files padded with plain word runs show the check has teeth: past the
// first chunk the pass would not run.
func TestWorstCaseEncodedPassInEveryChunk(t *testing.T) {
	t.Parallel()
	head := worstCaseHead(t)
	cases := map[string]struct {
		text      string
		wantEvery bool
	}{
		"plain short lines": {text: head + wordLines(MaxFileBytes-len(head), 100)},
		"plain long lines":  {text: head + wordLines(MaxFileBytes-len(head), 1000, 21379)},
	}
	for name, text := range worstCaseFiles(t) {
		cases["benchmark "+name] = struct {
			text      string
			wantEvery bool
		}{text: text, wantEvery: true}
	}
	for name, tc := range cases {
		if n := len(chunkBounds(tc.text)); n < 2 {
			t.Fatalf("%s: %d chunk, want several", name, n)
		}
		missing := chunksWithoutEncoded(tc.text)
		if tc.wantEvery && len(missing) > 0 {
			t.Errorf("%s: the encoded pass skips chunks %v", name, missing)
		}
		if !tc.wantEvery && len(missing) == 0 {
			t.Errorf("%s: every chunk holds an encoded separator, so it cannot show a skipped one", name)
		}
		if len(tc.text) != MaxFileBytes {
			t.Errorf("%s: %d bytes, want MaxFileBytes", name, len(tc.text))
		}
	}
}
