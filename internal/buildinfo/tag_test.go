package buildinfo

import "testing"

// TestTagged checks both forms of the release-tag grammar; the parity test
// in internal/tools/releaseverify holds the other readings to it.
func TestTagged(t *testing.T) {
	tests := []struct {
		version        string
		tagged, pushed bool
	}{
		{"v0.11.0", true, true},
		{"v1.2.3", true, true},
		{"v999999999.0.0", true, true},
		{"v0.11.0-rc.1", true, true},
		{"v0.11.0-rc1", true, false},
		{"v0.11.0-rc.10", true, true},
		{"v0.11.0-rc.0", false, false},
		{"v0.11.0-rc0", false, false},
		{"v0.11.0-rc.01", false, false},
		{"v0.11.0-rc.1234567890", false, false},
		{"v1234567890.0.0", false, false},
		{"v01.2.3", false, false},
		{"v1.02.3", false, false},
		{"v1.2.03-rc.1", false, false},
		{"dev", false, false},
		{"", false, false},
		{"0.11.0", false, false},
		{"v0.11.0-3-gabc1234", false, false},
		{"v0.11.0-rc.1-3-gabc1234", false, false},
		{"v0.11.0-dirty", false, false},
		{"v0.11.0-3-gabc1234-dirty", false, false},
		{"v0.11.1-0.20261217101010-abcdefabcdef", false, false},
		{"v0.11", false, false},
		{"v0.11.0\nv0.12.0", false, false},
		{"v0.11.0\n", false, false},
		{"v0.11.0-rc.1 ", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.version, func(t *testing.T) {
			if got := Tagged(tt.version); got != tt.tagged {
				t.Errorf("Tagged(%q) = %t, want %t", tt.version, got, tt.tagged)
			}
			if got := PushedTag(tt.version); got != tt.pushed {
				t.Errorf("PushedTag(%q) = %t, want %t", tt.version, got, tt.pushed)
			}
		})
	}
}
