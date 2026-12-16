package redact

import (
	"errors"
	"fmt"
	"regexp"
)

// MaxFileWork bounds one File call's detector work (#673), counted from the
// gates before any detector runs (checkWork). This repository's code joined
// to MaxFileBytes counts 812 million, 18 s on a busy i7-10510U;
// worstCaseFiles count 3.9 to 7.9 billion and are refused (TestFileWorkBounds).
const MaxFileWork int64 = 1664 << 20

// ErrFileTooCostly is File's error over MaxFileWork (redact_failed).
var ErrFileTooCostly = errors.New("file redaction work exceeds redact.MaxFileWork")

func checkWork(sets map[string]detectorSet, budget int64) error {
	var w int64
	for text, set := range sets {
		w += passWork(text, set)
	}
	if w > budget {
		return fmt.Errorf("redact file of %d pass-bytes: %w", w, ErrFileTooCostly)
	}
	return nil
}

// regexWeight is 16 for a regex with no literal prefix, whose NFA starts at
// every byte (100 to 350 ms a worst-case chunk; 0 to 4 ms with a prefix).
func regexWeight(re *regexp.Regexp) int64 {
	if prefix, _ := re.LiteralPrefix(); prefix == "" {
		return 16
	}
	return 1
}

func rulesWeight(rules []secretRule) (w int64) {
	for _, rule := range rules {
		w += regexWeight(rule.re)
	}
	return w
}

// gatedPasses gates once each text withoutFormat searches (counts: int64).
func (r *Redactor) gatedPasses(text string) map[string]detectorSet {
	sets := map[string]detectorSet{}
	withoutFormat(text, func(t string) []span { sets[t] = r.gated(t); return nil })
	return sets
}

// passWork counts one detectFile pass: the key scan and whole-file rules read
// the text, the rest each chunk, URL-shaped rules again encoded chunks.
func passWork(text string, set detectorSet) int64 {
	whole, chunked := set.splitWholeFile()
	work := int64(len(text)) * (1 + rulesWeight(whole.rules))
	if len(whole.encoded) > 0 && hasEncodedSeparator(text) {
		work += int64(len(text)) * rulesWeight(whole.encoded)
	}
	perChunk, encoded := rulesWeight(chunked.rules), rulesWeight(chunked.encoded)
	for _, d := range chunked.patterns {
		perChunk += regexWeight(d.re)
	}
	for _, c := range chunkBounds(text) {
		n := int64(c.end - c.start)
		if work += n * perChunk; encoded > 0 && hasEncodedSeparator(text[c.start:c.end]) {
			work += n * encoded
		}
	}
	return work
}
