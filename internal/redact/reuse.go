package redact

import (
	"context"
	"crypto/sha256"
	"slices"
	"sync"
)

// maxReuseSpans bounds the memory of a Detections: at about 56 bytes a span
// it holds at most about 32 MiB. entrySpans is what each file counts for its
// digest and map slot, so files with no span are bounded too.
const (
	maxReuseSpans = 1 << 19
	entrySpans    = 4
)

// Detections lets the Redactors made from it (NewRedactor) run the detectors
// once per distinct file content (#823): creep estimate redacts each file for
// every tier and again for its slices, and detection is nearly all of that
// time. Only the spans the detectors found are shared. The sweep, markers and
// run limits depend on what a Redactor has seen, so each keeps its own.
//
// The key is the SHA-256 of the whole text. Everything else detection reads
// is the same for the whole process (the embedded rules, the compiled
// detectors, MaxFileWork), and File is given no path: an input that varies
// must join the key (TestDetectionInputsAreTheKey). Only a detection that ran
// to its end is kept, never one the context cut or checkWork refused.
//
// It holds offsets and rule labels, no file text. The zero value is ready to
// use and safe for concurrent use; a Redactor from a nil one shares nothing.
type Detections struct {
	mu     sync.Mutex
	byText map[[sha256.Size]byte][]span
	used   int // spans held, plus entrySpans per file
	count  int
}

// NewRedactor returns a Redactor like NewWithContext whose File calls share
// their detections with every other Redactor made from d.
func (d *Detections) NewRedactor(ctx context.Context) (*Redactor, error) {
	r, err := NewWithContext(ctx)
	if err != nil {
		return nil, err
	}
	r.detections = d
	return r, nil
}

// Count returns how many detections ran to their end.
func (d *Detections) Count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.count
}

// lookup returns a copy of the spans kept for key: finish sorts its spans.
func (d *Detections) lookup(key [sha256.Size]byte) ([]span, bool) {
	if d == nil {
		return nil, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	found, ok := d.byText[key]
	return slices.Clone(found), ok
}

// keep stores a copy of a finished detection. One that no longer fits is
// dropped, so its file is detected again.
func (d *Detections) keep(key [sha256.Size]byte, found []span) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.count++
	cost := len(found) + entrySpans
	if _, ok := d.byText[key]; ok || d.used+cost > maxReuseSpans {
		return
	}
	if d.byText == nil {
		d.byText = map[[sha256.Size]byte][]span{}
	}
	d.byText[key] = slices.Clone(found)
	d.used += cost
}

// fileSpans returns what the detectors find in a whole file, reusing the
// detection of the same text when there is one.
func (r *Redactor) fileSpans(text string) ([]span, error) {
	key := sha256.Sum256([]byte(text))
	found, ok := r.detections.lookup(key)
	if !ok {
		sets := r.gatedPasses(text)
		if err := checkWork(sets, MaxFileWork); err != nil {
			return nil, err
		}
		found = withoutFormat(text, func(t string) []span { return r.detectFile(t, sets) })
	}
	if err := r.stopped(); err != nil {
		return nil, err // found may be cut: never kept
	}
	if !ok {
		r.detections.keep(key, found)
	}
	return found, nil
}
