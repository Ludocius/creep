package redact

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxFileBytes bounds one File call. Ordinary code costs 2 to 21 s per MiB
// on a 2019 laptop CPU, idle to busy (BenchmarkFileRepoCode). A file at the
// cap that wakes every rule and opens every gate (TestWorstCaseOpensEveryGate,
// TestWorstCaseEncodedPassInEveryChunk), with or without a format character
// (two passes), took 1.8 to 4.8 minutes on a quiet GitHub runner (AMD EPYC
// 7763; #647) and up to 17.7 on a busy i7-10510U (#609); File refuses it by
// its counted work (MaxFileWork, #673). The costliest admitted shapes measured
// (budgetFiles; not a proven bound) took 1.8 to 3.5 min on that laptop, 40 to
// 54 s on a runner (EPYC 9V74; BenchmarkFileEveryKeyword, redact-bench.yml).
// The chunks scan about 1.3 times the file at most (TestChunkScanIsBounded),
// the whole-file key scan is linear (TestFileBlankTailIsLinear), and larger
// files fail closed with ErrFileTooLarge.
const MaxFileBytes = 1 << 20

// MaxLineBytes bounds one line of a file given to File, newline included.
// Every line must fit in one chunk with the overlap that precedes it (see
// chunkBounds); longer lines are minified or generated data and fail closed
// with ErrLineTooLong.
const MaxLineBytes = (MaxInputBytes - chunkOverlap) / 2

// chunkOverlap is how far each chunk reaches back into the previous one.
// Every match whose bytes before the start of its last line number at most
// chunkOverlap is seen whole by some chunk (chunkBounds). TestChunkOverlapBound
// derives that reach from each regex's syntax tree: at most 284 bytes for the
// chunked rules and this package's detectors (a key name and a separator
// with a few blanks or newlines), so 4 KiB leaves a wide margin. The rules
// with no byte bound are not chunked: File runs them over the whole file
// (wholeFileRules).
const chunkOverlap = 4 << 10

var (
	// ErrFileTooLarge is returned by File for content over MaxFileBytes.
	ErrFileTooLarge = errors.New("file exceeds redact.MaxFileBytes")
	// ErrLineTooLong is returned by File for a line over MaxLineBytes.
	ErrLineTooLong = errors.New("line exceeds redact.MaxLineBytes")
)

// File redacts a whole file and returns the text that callers may then cut
// into fragments. It fails closed on content over MaxFileBytes, with a line
// over MaxLineBytes, with counted detector work over MaxFileWork
// (ErrFileTooCostly) and once the run's value map is full (ErrRunFull).
//
// Private keys and the rules with no bounded reach (wholeFileRules) are
// found over the whole file, so a key is masked from its BEGIN line to its
// END line wherever the file is later cut. The other detectors run on
// overlapping chunks of at most MaxInputBytes, cut at line ends; their spans
// are merged over the whole file before any marker is written, so a value
// found by two chunks is masked once, with one marker. A file holding a
// format character after its start goes through all of it twice (format.go).
// A Redactor from NewWithContext stops between detectors and chunks once its
// context is done and returns the context's cause, never partial text.
func (r *Redactor) File(content []byte) (string, error) {
	if len(content) > MaxFileBytes {
		return "", fmt.Errorf("redact file of %d bytes: %w", len(content), ErrFileTooLarge)
	}
	text := string(content)
	if n := longestLine(text); n > MaxLineBytes {
		return "", fmt.Errorf("redact file with a %d-byte line: %w", n, ErrLineTooLong)
	}
	sets := r.gatedPasses(text)
	if err := checkWork(sets, MaxFileWork); err != nil {
		return "", err
	}
	found := withoutFormat(text, func(t string) []span { return r.detectFile(t, sets) })
	if err := r.stopped(); err != nil {
		return "", err
	}
	return r.finish(text, found)
}

// wholeFileRules are the rules a match of which can start more than
// chunkOverlap bytes before its last line: through continuation lines of any
// length (the curl rules), runs of blanks (freemius, kubernetes, nuget) or
// wrapped lines (a base64 JWT, a private key). TestChunkOverlapBound derives
// the list from each regex. File runs them over the whole file, so no chunk
// cut can split one of their matches. On input crafted for them a match and
// the restarts after it can run past 64 KiB, so they may cost more than in
// chunks, still linear: the restart budget scales with the text either way
// (BenchmarkFileWholeFileRules).
var wholeFileRules = map[string]bool{
	"private-key":            true,
	"jwt-base64":             true,
	"curl-auth-header":       true,
	"curl-auth-user":         true,
	"freemius-secret-key":    true,
	"kubernetes-secret-yaml": true,
	"nuget-config-password":  true,
}

// detectFile runs private keys and the wholeFileRules over the whole text,
// the rest chunk by chunk, with the gates checkWork counted (sets): they open
// on the whole text, as gitleaks gates, so an AWS key id in one chunk still
// wakes the bare secret key detector in another.
func (r *Redactor) detectFile(text string, sets map[string]detectorSet) []span {
	set, ok := sets[text]
	if !ok { // never so from File; gating again only costs time
		set = r.gated(text)
	}
	whole, chunked := set.splitWholeFile()
	found := append(findPrivateKeys(text), whole.find(text)...)
	for _, c := range chunkBounds(text) {
		if chunked.stopped() {
			break
		}
		for _, sp := range chunked.find(text[c.start:c.end]) {
			sp.start += c.start
			sp.end += c.start
			found = append(found, sp)
		}
	}
	return found
}

// splitWholeFile returns the rules File runs over the whole text and the
// detectors it runs chunk by chunk.
func (s detectorSet) splitWholeFile() (whole, chunked detectorSet) {
	chunked.patterns = s.patterns
	whole.done, chunked.done = s.done, s.done
	whole.rules, chunked.rules = partitionWholeFile(s.rules)
	whole.encoded, chunked.encoded = partitionWholeFile(s.encoded)
	return whole, chunked
}

func partitionWholeFile(rules []secretRule) (whole, chunked []secretRule) {
	for _, rule := range rules {
		if rule.wholeFile {
			whole = append(whole, rule)
		} else {
			chunked = append(chunked, rule)
		}
	}
	return whole, chunked
}

// chunk is a byte range of the text, at most MaxInputBytes, that ends at a
// line end and starts at a line start or, after a long line, at a rune start
// inside it (nextChunkStart).
type chunk struct{ start, end int }

// chunkBounds cuts text into chunks that end at line ends, at most
// MaxInputBytes each, every chunk starting at or before chunkOverlap bytes
// before the end of the previous one (nextChunkStart).
//
// So every line L lies in some chunk together with the chunkOverlap bytes
// before it: take the last chunk k that starts at or before L's start minus
// chunkOverlap; chunk k+1 starts after that point and at or before
// chunkOverlap before chunk k's end, so chunk k ends past L's start, and
// since it ends at a line end, past L's end. A match ending on L whose
// earlier lines span at most chunkOverlap bytes is therefore whole in chunk k.
//
// Each chunk reaches back at most maxChunkOverlap bytes and holds more than
// MaxInputBytes-MaxLineBytes, so the bytes scanned stay within about 1.3
// times the file whatever its line lengths (TestChunkScanIsBounded).
// Progress follows from the same sizes: the next start falls after the
// chunk's start.
func chunkBounds(text string) []chunk {
	var out []chunk
	for start := 0; ; {
		end := lineStartBefore(text, start+MaxInputBytes)
		out = append(out, chunk{start, end})
		if end == len(text) {
			return out
		}
		next := nextChunkStart(text, end)
		if next <= start {
			// next <= start means a line over MaxLineBytes, which File
			// rejects; ending here keeps a broken caller from looping.
			return out
		}
		start = next
	}
}

// maxChunkOverlap bounds how far a chunk reaches back into the previous one.
const maxChunkOverlap = 2 * chunkOverlap

// nextChunkStart returns where the chunk after one ending at end starts:
// the last line start at least chunkOverlap before end, as long as that
// reaches back at most maxChunkOverlap. A longer line straddling that point
// would make the chunks overlap by up to MaxLineBytes (issue #102), so the
// chunk starts inside that line instead, chunkOverlap before end, moved back
// to a rune start. The guarantee only needs the start at or before end minus
// chunkOverlap. A cut inside a line changes the context ("^", "\b") only for
// a match starting right at the cut, which would reach back chunkOverlap
// bytes, far more than any bounded rule (TestChunkOverlapBound); elsewhere it
// can only add matches, which mask more, never less.
func nextChunkStart(text string, end int) int {
	reach := max(end-chunkOverlap, 0)
	if next := lineStartBefore(text, reach); end-next <= maxChunkOverlap {
		return next
	}
	for i := 0; i < utf8.UTFMax-1 && reach > 0 && !utf8.RuneStart(text[reach]); i++ {
		reach--
	}
	return reach
}

// lineStartBefore returns the last line start at or before pos, or the end
// of text when pos is past it.
func lineStartBefore(text string, pos int) int {
	if pos >= len(text) {
		return len(text)
	}
	return strings.LastIndexByte(text[:pos], '\n') + 1
}

// longestLine returns the length of the longest line, newline included.
func longestLine(text string) int {
	longest := 0
	for len(text) > 0 {
		n := strings.IndexByte(text, '\n') + 1
		if n == 0 {
			n = len(text)
		}
		longest = max(longest, n)
		text = text[n:]
	}
	return longest
}
