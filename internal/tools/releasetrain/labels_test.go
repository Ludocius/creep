package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// highlightsProblem says how highlights differ from the first categories of
// a .github/release.yml, or "". A heading is the start of the category's
// title without its emoji.
func highlightsProblem(releaseYML string) string {
	var notes struct {
		Changelog struct {
			Categories []struct {
				Title  string   `yaml:"title"`
				Labels []string `yaml:"labels"`
			} `yaml:"categories"`
		} `yaml:"changelog"`
	}
	if err := yaml.Unmarshal([]byte(releaseYML), &notes); err != nil {
		return err.Error()
	}
	categories := notes.Changelog.Categories
	if len(categories) < len(highlights) {
		return fmt.Sprintf("%d categories, want at least %d", len(categories), len(highlights))
	}
	for i, h := range highlights {
		_, title, _ := strings.Cut(categories[i].Title, " ")
		if !strings.HasPrefix(title, h.heading) || !slices.Equal(categories[i].Labels, h.labels) {
			return fmt.Sprintf("category %d is %q %v, highlights has %q %v", i+1, categories[i].Title, categories[i].Labels, h.heading, h.labels)
		}
	}
	return ""
}

// The drafted README note groups pull requests as the release notes do
// (#793 A10): same labels, same order.
func TestHighlightsMatchReleaseNotes(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", ".github", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	committed := strings.ReplaceAll(string(data), "\r\n", "\n")
	if problem := highlightsProblem(committed); problem != "" {
		t.Fatalf(".github/release.yml: %s", problem)
	}
	tests := []struct{ name, old, repl, want string }{
		{"label renamed", `["security"]`, `["type/security"]`, "category 2"},
		{"label added", `["type/feature"]`, `["type/feature", "enhancement"]`, "category 4"},
		{"label dropped", `, "type/false-negative"]`, `]`, "category 5"},
		{"category renamed", "Fixes", "Bugs", "category 5"},
		{"category inserted", "  categories:\n", "  categories:\n    - title: \"🧪 Tests\"\n      labels: [\"type/test\"]\n", "category 1"},
		{"no categories", "  categories:\n", "  groups:\n", "0 categories"},
		{"not YAML", "changelog:", "changelog: [", "yaml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if !strings.Contains(committed, tt.old) {
				t.Fatalf(".github/release.yml lacks %q", tt.old)
			}
			if problem := highlightsProblem(strings.Replace(committed, tt.old, tt.repl, 1)); !strings.Contains(problem, tt.want) {
				t.Fatalf("problem %q, want one naming %q", problem, tt.want)
			}
		})
	}
}
