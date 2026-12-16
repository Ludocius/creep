package redact

import (
	"errors"
	"fmt"
	"regexp"
)

// MaxFileWork bounds one File call's detector work (#673), counted from the
// gates before any detector runs (fileWork), the same on every machine.
// This repository's code joined to MaxFileBytes counts 812 million (18 s on
// a busy i7-10510U), worstCaseFiles 3.9 to 7.9 billion: the bound keeps
// twice the code and refuses them all (TestFileWorkBounds).
const MaxFileWork int64 = 1664 << 20

// ErrFileTooCostly is File's error over MaxFileWork (redact_failed).
var ErrFileTooCostly = errors.New("file redaction work exceeds redact.MaxFileWork")

func (r *Redactor) checkWork(text string, budget int64) error {
	if w := r.fileWork(text); w > budget {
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

// fileWork counts File's passes, two around a format character
// (withoutFormat), in int64: a crafted count overflows a 32-bit int.
func (r *Redactor) fileWork(text string) int64 {
	lead := leadingFormat(text)
	if !hasFormat(text[lead:]) {
		return r.passWork(text[lead:])
	}
	stripped, _ := stripFormat(text)
	return r.passWork(text) + r.passWork(stripped)
}

// passWork counts one detectFile pass with the gates text opens: the key
// scan and whole-file rules read the text, the chunked detectors each
// chunk, and URL-shaped rules again what holds an encoded separator.
func (r *Redactor) passWork(text string) int64 {
	whole, chunked := r.gated(text).splitWholeFile()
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
