package redact

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Protection (#673): a file whose counted detector work passes MaxFileWork
// is refused before any detector runs, in every shape that opens every
// gate: ErrFileTooCostly, no text, nothing stored, no context error (so the
// scan deadline's handling never takes it for the deadline), and the run
// goes on, so the next file is redacted. The count is exact work, not
// time, so the outcome is the same on every machine.
func TestFileWorkRefusesWorstCase(t *testing.T) {
	t.Parallel()
	const secret = "ghp_" + "abcdefghij0123456789ABCDEFGHIJ012345"
	r := newRedactor(t)
	for name, text := range worstCaseFiles(t) {
		out, err := r.File([]byte(text))
		if !errors.Is(err, ErrFileTooCostly) || out != "" || len(r.state.byValue) != 0 {
			t.Fatalf("%s: File = %d bytes, %v, %d values; want no text, ErrFileTooCostly, nothing stored", name, len(out), err, len(r.state.byValue))
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			t.Fatalf("%s: err = %v also reads as a context error", name, err)
		}
	}
	out, err := r.File([]byte("token = " + secret + "\n"))
	if err != nil || strings.Contains(out, secret) {
		t.Fatalf("next file = %q, %v; want it redacted", out, err)
	}
}

// The budget's margins (#673): this repository's code joined to
// MaxFileBytes keeps at least twice its density below MaxFileWork, the
// costliest admitted files fit it with one more line of their shape over
// it, and every shape that opens every gate is over it.
func TestFileWorkBounds(t *testing.T) {
	t.Parallel()
	r := newRedactor(t)
	admitted := map[string]string{
		"repository code":   repoCode(t, MaxFileBytes),
		"YAML config":       configLines(MaxFileBytes, yamlConfig),
		"properties config": configLines(MaxFileBytes, propertiesConfig),
	}
	for name, text := range admitted {
		if w := r.fileWork(text); w > MaxFileWork/2 {
			t.Errorf("%s at MaxFileBytes counts %d pass-bytes, over half of MaxFileWork (%d)", name, w, MaxFileWork)
		}
	}
	for name, text := range budgetFiles(t) {
		if w := r.fileWork(text); w > MaxFileWork || w < MaxFileWork*9/10 {
			t.Errorf("budget file %s counts %d pass-bytes, want within 10%% under MaxFileWork (%d)", name, w, MaxFileWork)
		}
		if closed, missing := closedGates(text), chunksWithoutEncoded(text); len(closed) > 0 || len(missing) > 0 {
			t.Errorf("budget file %s: closed gates %q, chunks without the encoded pass %v", name, closed, missing)
		}
	}
	for name, text := range worstCaseFiles(t) {
		if w := r.fileWork(text); w <= MaxFileWork {
			t.Errorf("worst case %s counts %d pass-bytes, within MaxFileWork (%d)", name, w, MaxFileWork)
		}
	}
}

// yamlConfig and propertiesConfig are dense service configs (A9 of the
// v0.11 release review): every line a key, URLs, hosts and credential keys
// with ${...} references, the non-Go text most likely to wake detectors.
const (
	yamlConfig = `service%d:
  url: "https://api%d.example.com/v1/items?limit=100"
  database:
    dsn: "postgres://app@db%d.internal:5432/app?sslmode=require"
    password: "${DB_PASSWORD_%d}"
  auth:
    api_token: "${API_TOKEN_%d}"
    issuer: https://login.example.com/realms/r%d
  retries: 3
  timeout_ms: 2500
`
	propertiesConfig = `svc%d.datasource.url=jdbc:postgresql://db%d.internal:5432/app
svc%d.datasource.username=app
svc%d.datasource.password=${DB_PASSWORD}
svc%d.security.oauth2.client.secret=${CLIENT_SECRET}
svc%d.endpoint=https://api.example.com/v1/items?id=%d&limit=50
svc%d.cache.ttl=300
`
)

// configLines repeats format, numbered, to n bytes cut at a line start.
func configLines(n int, format string) string {
	var b strings.Builder
	for i := 0; b.Len() < n; i++ {
		args := make([]any, strings.Count(format, "%d"))
		for j := range args {
			args[j] = i
		}
		fmt.Fprintf(&b, format, args...)
	}
	text := b.String()
	return text[:lineStartBefore(text, n)]
}

// fileWork counts every pass detectFile makes: a gate a line opens adds
// its detector's bytes, a format character after the start adds the
// stripped pass, a leading one adds nothing, and an encoded separator adds
// the URL-shaped rules' pass. checkWork admits exactly its budget.
func TestFileWorkCounts(t *testing.T) {
	t.Parallel()
	r := newRedactor(t)
	plain := strings.Repeat("x = 1\n", 2000)
	keyword := plain + "slack_token\n"
	format := plain[:6000] + zwsp + plain[6000:]
	encoded := keyword + "hooks.slack" + ".com%2Fservices\n"
	base := r.fileWork(plain)
	stripped, _ := stripFormat(format)
	cases := []struct {
		name string
		text string
		want func(got int64) bool
	}{
		{"plain code reads each byte once per open detector", plain, func(got int64) bool { return got > 0 && got%int64(len(plain)) == 0 }},
		{"a keyword wakes more passes", keyword, func(got int64) bool { return got > base+int64(len(plain)) }},
		{"a leading format run adds no pass", ch(0xfeff) + plain, func(got int64) bool { return got == base }},
		{"a format character after the start adds the stripped pass", format, func(got int64) bool {
			return got == passWork(format, r.gated(format))+passWork(stripped, r.gated(stripped))
		}},
		{"an encoded separator adds the URL-shaped pass", encoded, func(got int64) bool {
			return got > r.fileWork(keyword+"hooks.slack"+".com%2Gservices\n")
		}},
	}
	for _, tc := range cases {
		if got := r.fileWork(tc.text); !tc.want(got) {
			t.Errorf("%s: fileWork = %d (plain %d)", tc.name, got, base)
		}
	}
	w := r.fileWork(keyword)
	if err := checkWork(r.gatedPasses(keyword), w); err != nil {
		t.Errorf("checkWork at exactly its budget: %v", err)
	}
	if err := checkWork(r.gatedPasses(keyword), w-1); !errors.Is(err, ErrFileTooCostly) {
		t.Errorf("checkWork one pass-byte over: %v, want ErrFileTooCostly", err)
	}
}

// fileWork is the work File counts on text: every pass, gated once each.
func (r *Redactor) fileWork(text string) (w int64) {
	for t, set := range r.gatedPasses(text) {
		w += passWork(t, set)
	}
	return w
}

// Gating once (#673 T5): detectFile searches with the set checkWork counted,
// never a set of its own, and gates afresh, failing closed, only for a text
// it was handed no set for.
func TestDetectFileUsesCountedGates(t *testing.T) {
	t.Parallel()
	r := newRedactor(t)
	text := "token = ghp_" + "abcdefghij0123456789ABCDEFGHIJ012345\n"
	cases := []struct {
		name string
		sets map[string]detectorSet
		want bool
	}{
		{"counted gates", r.gatedPasses(text), true},
		{"closed gates are not reopened", map[string]detectorSet{text: {}}, false},
		{"no set gates afresh", map[string]detectorSet{}, true},
	}
	for _, tc := range cases {
		if got := len(r.detectFile(text, tc.sets)) > 0; got != tc.want {
			t.Errorf("%s: found = %v, want %v", tc.name, got, tc.want)
		}
	}
}
