package redact

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// scannedBytes is what the chunked detectors read for text: the sum of the
// chunk lengths.
func scannedBytes(text string) int {
	total := 0
	for _, c := range chunkBounds(text) {
		total += c.end - c.start
	}
	return total
}

// Lines near MaxLineBytes once made chunks overlap by up to a whole line,
// so a crafted file of the same size was scanned about 2.5 times as much as
// ordinary code (issue #102). Counting bytes keeps the test exact.
func TestChunkScanIsBounded(t *testing.T) {
	t.Parallel()
	skipUnderRace(t)
	const maxRatio = 1.2
	short := float64(scannedBytes(textWithLines(MaxFileBytes, 100)))
	var shapes [][]int
	for a := 1; a <= MaxLineBytes; a += 997 {
		for _, b := range []int{1, 100, 1000, chunkOverlap, 21379, MaxLineBytes - a%2} {
			shapes = append(shapes, []int{a, b})
		}
	}
	shapes = append(shapes,
		[]int{MaxLineBytes, chunkOverlap + 1, 1},
		[]int{MaxLineBytes, 2 * chunkOverlap, 100},
		[]int{30000, 1000, 21379, 5000},
		[]int{MaxLineBytes, 1, chunkOverlap - 1, 2*chunkOverlap + 1})
	worst, worstShape := 0.0, []int(nil)
	for _, shape := range shapes {
		text := textWithLines(MaxFileBytes, shape...)
		if ratio := float64(scannedBytes(text)) / short; ratio > worst {
			worst, worstShape = ratio, shape
		}
	}
	alternating := float64(scannedBytes(textWithLines(MaxFileBytes, 1000, 21379))) / short
	t.Logf("alternating 1000/21379: %.3fx short lines; worst %v: %.3fx", alternating, worstShape, worst)
	if worst > maxRatio {
		t.Errorf("lines %v scan %.3fx the bytes of short lines, over %.1fx", worstShape, worst, maxRatio)
	}
}

// BenchmarkFileEveryKeyword measures the worst case documented on
// MaxFileBytes: the costliest files File admits under MaxFileWork
// (budgetFiles), which wake the rules slowest per pass-byte and open every
// detector gate. The shapes that open every gate at MaxFileBytes
// (worstCaseFiles) are refused before any detector runs
// (TestFileWorkRefusesWorstCase). With CREEP_REDACT_CEILING set, as
// redact-bench.yml sets it on its monthly run (#673), a shape slower than
// that per File call fails. Unset, it only measures; no test reads a clock.
func BenchmarkFileEveryKeyword(b *testing.B) {
	ceiling, err := benchCeiling(os.Getenv(redactCeilingEnv))
	if err != nil {
		b.Fatal(err)
	}
	for name, text := range budgetFiles(b) {
		b.Run(name, func(b *testing.B) {
			r := newRedactor(b)
			b.SetBytes(int64(len(text)))
			for b.Loop() {
				if _, err := r.File([]byte(text)); err != nil {
					b.Fatal(err)
				}
			}
			if per := b.Elapsed() / time.Duration(b.N); ceiling > 0 && per > ceiling {
				b.Errorf("%s took %v per File call, over the %v ceiling (%s)", name, per, ceiling, redactCeilingEnv)
			}
		})
	}
}

// redactCeilingEnv names the per-shape time ceiling of
// BenchmarkFileEveryKeyword, a Go duration.
const redactCeilingEnv = "CREEP_REDACT_CEILING"

// benchCeiling parses the ceiling: empty means none; anything else must be
// a positive duration, so a typo fails the run instead of passing it.
func benchCeiling(value string) (time.Duration, error) {
	if value == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("%s=%q: %w", redactCeilingEnv, value, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("%s=%q: want a positive duration", redactCeilingEnv, value)
	}
	return d, nil
}

// A ceiling that does not parse, or is not positive, must fail the
// monthly run rather than measure with no ceiling at all.
func TestBenchCeiling(t *testing.T) {
	t.Parallel()
	cases := []struct {
		value   string
		want    time.Duration
		wantErr bool
	}{
		{value: "", want: 0},
		{value: "10m", want: 10 * time.Minute},
		{value: "90s", want: 90 * time.Second},
		{value: "10", wantErr: true},
		{value: "ten minutes", wantErr: true},
		{value: "0s", wantErr: true},
		{value: "-5m", wantErr: true},
		{value: " 10m", wantErr: true},
	}
	for _, tc := range cases {
		got, err := benchCeiling(tc.value)
		if (err != nil) != tc.wantErr || got != tc.want {
			t.Errorf("benchCeiling(%q) = %v, %v; want %v, error %t", tc.value, got, err, tc.want, tc.wantErr)
		}
	}
}

// wordLines is textWithLines of word runs, cut to exactly n bytes.
func wordLines(n int, sizes ...int) string {
	return strings.ReplaceAll(textWithLines(n, sizes...), "x", "a")[:n]
}
