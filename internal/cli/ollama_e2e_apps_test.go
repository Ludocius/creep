package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestE2EAppsAreScannable runs without a model, in every CI test run, so a
// live run cannot meet a broken app days later: each app under
// testdata/apps has both twins and an expected.json naming at least one
// finding.
func TestE2EAppsAreScannable(t *testing.T) {
	for _, name := range e2eAllApps(t) {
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

// TestE2ELiveAppsRotate starts the rotation on every day of a year: each
// run scans the bounded number of distinct apps, the same ones at any hour
// of the day, and consecutive days cover every app.
func TestE2ELiveAppsRotate(t *testing.T) {
	first := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	for _, n := range []int{0, 1, e2eAppsPerRun, e2eAppsPerRun + 1, 14, 15, 16} {
		t.Run(fmt.Sprintf("%d apps", n), func(t *testing.T) {
			apps := make([]string, n)
			for i := range apps {
				apps[i] = fmt.Sprintf("app-%02d", i)
			}
			cycle := (n + e2eAppsPerRun - 1) / e2eAppsPerRun
			for d := range 366 {
				seen := map[string]bool{}
				for c := range cycle {
					day := first.AddDate(0, 0, d+c)
					got := e2eLiveApps(apps, day, e2eAppsPerRun)
					distinct := map[string]bool{}
					for _, a := range got {
						distinct[a], seen[a] = true, true
					}
					if len(got) != min(n, e2eAppsPerRun) || len(distinct) != len(got) {
						t.Fatalf("%s: %v, want %d distinct apps", day.Format(time.DateOnly), got, min(n, e2eAppsPerRun))
					}
					if late := e2eLiveApps(apps, day.Add(24*time.Hour-time.Second), e2eAppsPerRun); !slices.Equal(got, late) {
						t.Fatalf("%s: %v at midnight, %v at its end", day.Format(time.DateOnly), got, late)
					}
				}
				if len(seen) != n {
					t.Fatalf("%d runs from day %d cover %d of %d apps", cycle, d, len(seen), n)
				}
			}
		})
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
