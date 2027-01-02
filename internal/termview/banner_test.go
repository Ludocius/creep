package termview

import (
	"strings"
	"testing"
)

const tagline = "finds the flaws hiding in your code"

// The look: ASCII without Unicode, the two e green, and no color with
// NO_COLOR.
func TestBannerLook(t *testing.T) {
	ascii := Banner(Style{Live: true, Width: bannerWidth}, "v0.15.0")
	if !strings.HasPrefix(ascii, "  ########  ########  ########  ########  ########\n  ##        ##    ##  ##") || !strings.HasSuffix(ascii, tagline+"    v0.15.0\n\n") {
		t.Errorf("ASCII banner:\n%s", ascii)
	}
	for l := range strings.Lines(ascii) {
		if columns(strings.TrimSpace(l)) >= bannerWidth {
			t.Errorf("line wider than bannerWidth: %q", l)
		}
	}
	colored := Banner(Style{Live: true, Color: true, Unicode: true, Width: bannerWidth}, "v0.15.0")
	if n := strings.Count(colored, green); n != 10 {
		t.Errorf("%d green letters rows, want the two e in five rows", n)
	}
}

// Protection (#809): the version is escaped like any other text.
func TestBannerHostileVersion(t *testing.T) {
	got := Banner(Style{Live: true, Width: 80}, "v1\x1b[2J\u202e")
	if !strings.Contains(got, `v1\x1b[2J\u202e`) || strings.ContainsAny(got, "\x1b\u202e") {
		t.Errorf("version not escaped: %q", got)
	}
}

// Where it may not be drawn, or a line would wrap, there is no banner.
func TestBannerLeftOut(t *testing.T) {
	for name, style := range map[string]Style{"no animation": {TTY: true, Width: 80}, "narrow": {Live: true, Width: bannerWidth - 1}} {
		if got := Banner(style, "v0.15.0"); got != "" {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}
