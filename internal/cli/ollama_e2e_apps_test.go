package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestE2ELiveAppsExist runs without a model, in every CI test run, so the
// live run's stated app list cannot go stale: each listed app exists under
// testdata/apps with both twins and an expected.json naming at least one
// finding, and no app is listed twice.
func TestE2ELiveAppsExist(t *testing.T) {
	if len(e2eLiveApps) == 0 {
		t.Fatal("e2eLiveApps is empty: the live run would scan nothing")
	}
	for i, name := range e2eLiveApps {
		if slices.Contains(e2eLiveApps[:i], name) {
			t.Errorf("%s is listed twice", name)
		}
		dir := filepath.Join(e2eApps, name)
		if _, err := e2eExpectedOf(dir); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		for _, variant := range []string{"vulnerable", "safe"} {
			if info, err := os.Stat(filepath.Join(dir, variant)); err != nil || !info.IsDir() {
				t.Errorf("%s has no %s twin: %v", name, variant, err)
			}
		}
	}
}

func TestE2EExpectedOfRefuses(t *testing.T) {
	tests := []struct {
		name     string
		expected string // empty: no expected.json at all
		want     string
	}{
		{"missing file", "", "expected.json"},
		{"malformed", "{", "unexpected end"},
		{"no findings", `{"vulnerable":[]}`, "no vulnerable findings"},
		{"findings absent", `{"safe":[]}`, "no vulnerable findings"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if tt.expected != "" {
				if err := os.WriteFile(filepath.Join(dir, "expected.json"), []byte(tt.expected), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err := e2eExpectedOf(dir)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("e2eExpectedOf = %v, want an error containing %q", err, tt.want)
			}
		})
	}
	got, err := e2eExpectedOf(filepath.Join(e2eApps, "flask"))
	if err != nil || len(got) == 0 {
		t.Fatalf("flask: %v, %d findings", err, len(got))
	}
}
