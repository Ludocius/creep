package selfupdate

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestNewer orders tags, refusing anything that is not a release tag.
func TestNewer(t *testing.T) {
	tests := []struct {
		tag, current string
		want         bool
	}{
		{"v0.12.0", "v0.11.0", true},
		{"v0.12.0", "v0.12.0", false},
		{"v0.11.9", "v0.12.0", false},
		{"v1.0.0", "v0.99.99", true},
		{"v0.10.0", "v0.9.0", true}, // numeric, not lexical
		{"v0.12.0", "v0.12.0-rc.2", true},
		{"v0.12.0", "v0.12.0-rc2", true},
		{"v0.12.0-rc.1", "v0.11.0", false}, // a candidate is never installed
		{"v0.12.0", "dev", false},
		{"v0.12.0", "v0.11.0-3-gabc", false},
		{"v0.12.0", "v0.11.0-dirty", false},
		{"0.12.0", "v0.11.0", false},
		{"v0.12", "v0.11.0", false},
		{"v00.12.0", "v0.11.0", false},
		{"v0.12.0\n", "v0.11.0", false},
		{"v9999999999.0.0", "v0.11.0", false}, // past the 9-digit bound
	}
	for _, tt := range tests {
		if got := Newer(tt.tag, tt.current); got != tt.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", tt.tag, tt.current, got, tt.want)
		}
	}
}

// TestDue spaces update checks: at most once per period, and a stamp dated
// in the future (a clock set back) does not stop checks for good.
func TestDue(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	every := 7 * 24 * time.Hour
	stamp := filepath.Join(t.TempDir(), "last-check")
	if !Due(stamp, now, every) {
		t.Fatal("no stamp: want due")
	}
	tests := []struct {
		name    string
		checked time.Time
		want    bool
	}{
		{"just checked", now, false},
		{"a day ago", now.Add(-24 * time.Hour), false},
		{"a period ago", now.Add(-every), true},
		{"in the future", now.Add(time.Hour), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := Touch(stamp, tt.checked); err != nil {
				t.Fatal(err)
			}
			if got := Due(stamp, now, every); got != tt.want {
				t.Fatalf("Due = %v, want %v", got, tt.want)
			}
		})
	}
	if err := os.Remove(stamp); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(stamp, 0o700); err != nil {
		t.Fatal(err)
	}
	if !Due(stamp, now, every) {
		t.Fatal("a directory as stamp: want due")
	}
}

// TestExtractBinaryRefuses keeps only a plain creep file at the archive
// root.
func TestExtractBinaryRefuses(t *testing.T) {
	tests := []struct {
		name   string
		zipped bool
		files  map[string]string
	}{
		{"tar without creep", false, map[string]string{"LICENSE": "x"}},
		{"tar with creep in a folder", false, map[string]string{"creep_1/creep": "x"}},
		{"empty binary", false, map[string]string{"creep": ""}},
		{"zip without creep.exe", true, map[string]string{"creep": "x"}},
		{"not an archive", false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			archive := []byte("not an archive")
			if tt.files != nil {
				archive = archiveWith(t, tt.zipped, tt.files)
			}
			name := "creep"
			if tt.zipped {
				name = "creep.exe"
			}
			if _, err := extractBinary(archive, tt.zipped, name); err == nil {
				t.Fatal("extractBinary accepted the archive")
			}
		})
	}
}
