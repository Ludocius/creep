package redact

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// Values no rule masks without their key, so only a detection of the right
// text or the sweep can hide them.
const (
	reuseSecret = "Q7xZ9kLm" + "P4r2Wv8s"
	reuseToken  = "ghp_" + "0123456789abcdefghijABCDEFGHIJ012345"
)

func sharingRedactor(t testing.TB, d *Detections) *Redactor {
	t.Helper()
	r, err := d.NewRedactor(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Protection (#823): a Redactor that reuses detections returns, for every
// file of a run, the text, the error and the known values a Redactor that
// detects afresh does, whatever the Redactor that made the detections knew.
func TestReusedDetectionEqualsFresh(t *testing.T) {
	t.Parallel()
	keyed, bare := "token = \""+reuseSecret+"\"\n", "see "+reuseSecret+" in the log\n"
	var placeholders []string
	for c := byte('a'); c <= 'j'; c++ {
		placeholders = append(placeholders, placeholderFile(c, 48))
	}
	tests := []struct {
		name    string
		files   []string
		wantErr error // of the last file
	}{
		{"no secret, empty file", []string{"x := 1\n", ""}, nil},
		{"secrets and personal data", []string{"a = '" + reuseToken + "' # ana@example.com\n" + keyed}, nil},
		{"secret first seen in an earlier file", []string{keyed, bare}, nil},
		{"secret first seen in a later file", []string{bare, keyed, bare}, nil},
		{"format character inside a token", []string{"k = gh\u200b" + reuseToken[2:] + "\n", "\ufeff" + keyed}, nil},
		{"forged marker", []string{"<SECRET_GITHUB_PAT_1> " + reuseToken + "\n"}, nil},
		{"over the call's share", []string{keyed, placeholderFile('x', 60)}, ErrTooManyValues},
		{"full run", placeholders, ErrRunFull},
		{"refused by MaxFileWork", []string{keyed, worstCaseFiles(t)["short lines"]}, ErrFileTooCostly},
		{"over the size cap", []string{strings.Repeat("a\n", MaxFileBytes/2+1)}, ErrFileTooLarge},
		{"over the line cap", []string{strings.Repeat("a", MaxLineBytes+1)}, ErrLineTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var d Detections
			// Warmed backwards, by a Redactor that knows other values.
			warm := sharingRedactor(t, &d)
			for i := range tt.files {
				_, _ = warm.File([]byte(tt.files[len(tt.files)-1-i]))
			}
			before := d.Count()
			fresh, reusing := newRedactor(t), sharingRedactor(t, &d)
			var last error
			var out string
			for i, f := range tt.files {
				want, wantErr := fresh.File([]byte(f))
				got, gotErr := reusing.File([]byte(f))
				if got != want || fmt.Sprint(gotErr) != fmt.Sprint(wantErr) {
					t.Fatalf("file %d: reused = %q, %v; fresh = %q, %v", i, got, gotErr, want, wantErr)
				}
				if !maps.Equal(reusing.state.byValue, fresh.state.byValue) {
					t.Fatalf("file %d: the reusing Redactor knows other values than the fresh one", i)
				}
				last, out = gotErr, got
			}
			if !errors.Is(last, tt.wantErr) {
				t.Errorf("last error = %v, want %v", last, tt.wantErr)
			}
			if strings.Contains(out, reuseSecret) {
				t.Errorf("the last file shows the secret: %q", out)
			}
			if d.Count() != before {
				t.Errorf("the second Redactor ran %d detections, want none", d.Count()-before)
			}
		})
	}
}

// Protection (#823): only the exact content reuses a detection. A
// neighbor of a known text (moved, edited, longer, re-encoded) and a text of
// the same length are detected on their own and give what a fresh call gives.
// The filler is long, so a key made of only the start of the text fails.
func TestReuseKeyIsTheExactContent(t *testing.T) {
	filler := strings.Repeat("xxxxxxxxxxxx\n", 400)
	base := filler + "token = \"" + reuseSecret + "\"\n"
	texts := map[string]string{
		"secret moved, same length":    "token = \"" + reuseSecret + "\"\n" + filler,
		"one byte of the value":        strings.Replace(base, "Q7x", "Q8x", 1),
		"letter case of the value":     strings.Replace(base, "Q7x", "q7x", 1),
		"one byte more before":         "x" + base,
		"second secret, same prefix":   base + "a = " + reuseToken + "\n",
		"byte order mark":              "\ufeff" + base,
		"key that makes it a secret":   strings.Replace(base, "token", "tokem", 1),
		"no final newline":             strings.TrimSuffix(base, "\n"),
		"windows line ends":            strings.ReplaceAll(base, "\n", "\r\n"),
		"invalid UTF-8 for a neighbor": "\xff" + base[1:],
	}
	for name, text := range texts {
		t.Run(name, func(t *testing.T) {
			var d Detections
			for _, first := range []string{base, strings.Repeat("x", len(text))} {
				if _, err := sharingRedactor(t, &d).File([]byte(first)); err != nil {
					t.Fatal(err)
				}
			}
			want, err := newRedactor(t).File([]byte(text))
			if err != nil {
				t.Fatal(err)
			}
			got, err := sharingRedactor(t, &d).File([]byte(text))
			if err != nil || got != want {
				t.Fatalf("File = %q, %v; want %q", got, err, want)
			}
			if d.Count() != 3 {
				t.Errorf("%d detections, want 3", d.Count())
			}
		})
	}
}

// Protection (#823): the key is the content alone, so a Redactor may hold
// nothing else that changes what is detected. A new field that does must
// join the key in fileSpans before it is added here.
func TestDetectionInputsAreTheKey(t *testing.T) {
	var got []string
	for _, f := range reflect.VisibleFields(reflect.TypeFor[Redactor]()) {
		got = append(got, f.Name)
	}
	if want := []string{"rules", "ctx", "mu", "state", "detections"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Redactor fields = %v, want %v", got, want)
	}
	a, b := newRedactor(t), sharingRedactor(t, new(Detections))
	if len(a.rules) == 0 || &a.rules[0] != &b.rules[0] {
		t.Error("Redactors do not share one rule set, so the rules must join the key")
	}
}

// Protection (#823): a call the context stopped keeps no detection, so a
// later Redactor masks the file, and a stopped Redactor gets no text from a
// detection that is there.
func TestStoppedCallNeverSharesDetection(t *testing.T) {
	text := []byte("token = " + reuseToken + "\n")
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(errTestDeadline)
	var d Detections
	stopped, err := d.NewRedactor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, when := range []string{"before any detection", "with a kept detection"} {
		if out, err := stopped.File(text); out != "" || !errors.Is(err, errTestDeadline) {
			t.Fatalf("%s: stopped File = %q, %v; want no text and the cause", when, out, err)
		}
		out, err := sharingRedactor(t, &d).File(text)
		if err != nil || strings.Contains(out, reuseToken) {
			t.Fatalf("%s: live File = %q, %v; want the token masked", when, out, err)
		}
		if d.Count() != 1 {
			t.Fatalf("%s: %d detections, want the live one only", when, d.Count())
		}
	}
}

// Protection (#823): what a Detections holds is bounded, files without a
// span included; past the bound a file is detected again and masked.
func TestDetectionsAreBounded(t *testing.T) {
	text := "token = " + reuseToken + "\n"
	tests := []struct {
		name string
		used int
		kept bool
	}{
		{"room left", 0, true},
		{"no room", maxReuseSpans - entrySpans, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Detections{used: tt.used}
			for range 2 {
				out, err := sharingRedactor(t, &d).File([]byte(text))
				if err != nil || strings.Contains(out, reuseToken) {
					t.Fatalf("File = %q, %v; want the token masked", out, err)
				}
			}
			if kept := len(d.byText) == 1; kept != tt.kept || d.used > maxReuseSpans {
				t.Errorf("kept = %t, want %t; %d spans used", kept, tt.kept, d.used)
			}
			if want := map[bool]int{true: 1, false: 2}[tt.kept]; d.Count() != want {
				t.Errorf("%d detections, want %d", d.Count(), want)
			}
		})
	}
	var d Detections
	d.keep([32]byte{}, nil)
	if d.used != entrySpans {
		t.Errorf("a file with no span counts %d, want %d", d.used, entrySpans)
	}
}

// The caller owns the spans it gets and the ones it gave: finish sorts them
// and adds the sweep's, which must not reach another Redactor.
func TestKeptSpansAreCopies(t *testing.T) {
	var d Detections
	key := [32]byte{1}
	given := []span{{start: 1, end: 2}}
	d.keep(key, given)
	given[0].end = 9
	for range 2 {
		got, ok := d.lookup(key)
		if !ok || len(got) != 1 || got[0].end != 2 {
			t.Fatalf("lookup = %v, %t; want the span as kept", got, ok)
		}
		got[0].end = 9
	}
}

// Redactors on several goroutines share detections without one's sweep or
// sorting reaching another's spans (run with -race on Linux).
func TestDetectionsAreSafeForConcurrentUse(t *testing.T) {
	files := []string{
		"token = \"" + reuseSecret + "\"\n",
		"b = " + reuseToken + " # ana@example.com " + reuseSecret + "\n",
		"see " + reuseSecret + "\n",
	}
	fresh := newRedactor(t)
	var want []string
	for _, f := range files {
		out, err := fresh.File([]byte(f))
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, out)
	}
	var d Detections
	var wg sync.WaitGroup
	for range 8 {
		r := sharingRedactor(t, &d)
		wg.Go(func() {
			for i, f := range files {
				if out, err := r.File([]byte(f)); err != nil || out != want[i] {
					t.Errorf("file %d = %q, %v; want %q", i, out, err, want[i])
				}
			}
		})
	}
	wg.Wait()
}
