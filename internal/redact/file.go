package redact

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// MaxFileBytes bounds one File call. Ordinary code costs about 2 s per MiB
// on a 2019 laptop CPU (BenchmarkFileRepoCode). The worst case is a file at
// the cap crafted to wake every rule and open every detector gate
// (TestWorstCaseOpensEveryGate), in short or in alternating long lines, with
// or without a format character outside a leading run, which makes every
// detector run twice (format.go), with an encoded separator in every chunk
// so the encoded pass runs on each (TestWorstCaseEncodedPassInEveryChunk).
// BenchmarkFileEveryKeyword at -benchtime=1x on a quiet GitHub-hosted
// ubuntu-latest runner (AMD EPYC 7763, 4 vCPUs; #647, redact-bench.yml)
// took 1.8 minutes for short lines, 2.4 for long lines, 3.6 and 4.8 for
// each with a format character; redact-bench.yml fails a shape over 10
// minutes, monthly (#673). A slower or busy machine takes longer: before
// the encoded pass ran in every chunk, an i7-10510U at 51 to 98% load took
// up to 17.7 (#609). File stops such a file at MaxFileTime and fails
// closed with ErrFileTooSlow, so a call costs at most about a minute. Line
// lengths cannot raise the bytes scanned much: the chunks scan about 1.2
// times the bytes of the short-line shape at most, about 1.3 times the
// file (TestChunkScanIsBounded), and the whole-file key scan is linear
// (TestFileBlankTailIsLinear). A larger cap would let one hostile file
// stall a scan for longer; larger files fail closed with ErrFileTooLarge.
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
// over MaxLineBytes, past MaxFileTime (ErrFileTooSlow) and once the run's
// value map is full (ErrRunFull).
//
// Private keys and the rules with no bounded reach (wholeFileRules) are
// found over the whole file, so a key is masked from its BEGIN line to its
// END line wherever the file is later cut. The other detectors run on
// overlapping chunks of at most MaxInputBytes, cut at line ends; their spans
// are merged over the whole file before any marker is written, so a value
// found by two chunks is masked once, with one marker. A file holding a
// format character after its start goes through all of it twice (format.go).
// A Redactor from NewWithContext stops between detectors and chunks once its
// context is done and returns the context's cause, never partial text; any
// Redactor stops the same way past MaxFileTime and returns ErrFileTooSlow.
func (r *Redactor) File(content []byte) (string, error) {
	if len(content) > MaxFileBytes {
		return "", fmt.Errorf("redact file of %d bytes: %w", len(content), ErrFileTooLarge)
	}
	text := string(content)
	if n := longestLine(text); n > MaxLineBytes {
		return "", fmt.Errorf("redact file with a %d-byte line: %w", n, ErrLineTooLong)
	}
	ctx, cancel := r.fileContext()
	defer cancel()
	found := withoutFormat(text, func(t string) []span { return r.detectFile(t, ctx.Done()) })
	if err := fileStopped(ctx); err != nil {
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

// detectFile finds private keys and runs the wholeFileRules over the whole
// text, and every other detector chunk by chunk, with spans in whole-text
// offsets. Gates open on the whole text, as gitleaks gates on the whole file,
// so an AWS key id in one chunk still wakes the bare secret key detector in
// another.
func (r *Redactor) detectFile(text string, done <-chan struct{}) []span {
	set := r.gated(text)
	set.done = done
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
