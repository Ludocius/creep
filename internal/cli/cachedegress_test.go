package cli

import (
	"regexp"
	"strconv"
	"testing"
)

// Since #716 a run whose discovery replies come from .creep/cache (a
// replay, a resume, a re-scan) counts those files as served from the
// cache, not as sent, so its discovery egress line differs from the line
// of the run that recorded them. asIfSent rewrites that line, in the text
// summary and in Markdown, to the one a run that sent every file prints,
// with the same total, so a replay is still compared with its recording
// byte for byte everywhere else. Every other line is left as it is.
func asIfSent(s string) string {
	s = textCachedLine.ReplaceAllStringFunc(s, func(line string) string {
		m := textCachedLine.FindStringSubmatch(line)
		return "discovery: " + strconv.Itoa(atoiOr0(m[1])+atoiOr0(m[2])) + " whole source files sent, redacted\n"
	})
	s = mdCachedLine.ReplaceAllStringFunc(s, func(line string) string {
		m := mdCachedLine.FindStringSubmatch(line)
		return "Discovery sent " + strconv.Itoa(atoiOr0(m[1])) + " whole source files, each redacted, to the model; reader requests sent slices."
	})
	return mdMixedLine.ReplaceAllStringFunc(s, func(line string) string {
		m := mdMixedLine.FindStringSubmatch(line)
		return "Discovery sent " + strconv.Itoa(atoiOr0(m[1])+atoiOr0(m[2])) + " whole source files, each redacted, to the model; reader requests sent slices."
	})
}

var (
	textCachedLine = regexp.MustCompile(`discovery: (?:no|(\d+)) whole source files sent(?:, redacted)?; (\d+) served from \.creep/cache, not sent again\n`)
	mdCachedLine   = regexp.MustCompile(`Discovery sent no source files in this run: the replies for its (\d+) whole source files were served from \.creep/cache\.`)
	mdMixedLine    = regexp.MustCompile(`Discovery sent (\d+) whole source files, each redacted, to the model; (\d+) more were served from \.creep/cache and not sent again; reader requests sent slices\.`)
)

// discoveryLine is the text summary's discovery egress line, "" if none.
func discoveryLine(out string) string {
	return discoveryLineRe.FindString(out)
}

var discoveryLineRe = regexp.MustCompile(`(?m)^discovery: .*$`)

// cachedLine is the discovery line of a run whose every batch the cache
// served: what a replay, or a resume past discovery, must print.
func cachedLine(total int) string {
	return "discovery: no whole source files sent; " + strconv.Itoa(total) + " served from .creep/cache, not sent again"
}

// checkDiscoverySplit asserts the split asIfSent folds: got's discovery
// line is want's (every file sent) when sent, else every file cached.
func checkDiscoverySplit(t *testing.T, got, want string, sent bool) {
	t.Helper()
	line := discoveryLine(want)
	if !sent {
		total := 0
		if m := regexp.MustCompile(`discovery: (\d+) whole`).FindStringSubmatch(line); m != nil {
			total = atoiOr0(m[1])
		}
		line = cachedLine(total)
	}
	if g := discoveryLine(got); g != line || line == "" {
		t.Errorf("discovery line %q, want %q", g, line)
	}
}

func atoiOr0(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// asIfSent rewrites only the cached forms, to the sent form with the same
// total, and leaves a run that sent every file as it is.
func TestAsIfSent(t *testing.T) {
	tests := []struct{ in, want string }{
		{"discovery: no whole source files sent; 3 served from .creep/cache, not sent again\nnext\n", "discovery: 3 whole source files sent, redacted\nnext\n"},
		{"discovery: 2 whole source files sent, redacted; 5 served from .creep/cache, not sent again\n", "discovery: 7 whole source files sent, redacted\n"},
		{"discovery: 4 whole source files sent, redacted\n", "discovery: 4 whole source files sent, redacted\n"},
		{"Discovery sent no source files in this run: the replies for its 39 whole source files were served from .creep/cache.\n",
			"Discovery sent 39 whole source files, each redacted, to the model; reader requests sent slices.\n"},
		{"Discovery sent 2 whole source files, each redacted, to the model; 5 more were served from .creep/cache and not sent again; reader requests sent slices.",
			"Discovery sent 7 whole source files, each redacted, to the model; reader requests sent slices."},
	}
	for _, tt := range tests {
		if got := asIfSent(tt.in); got != tt.want {
			t.Errorf("asIfSent(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
