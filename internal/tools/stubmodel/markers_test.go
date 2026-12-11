package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// repoFile reads a file of creep itself, relative to the repository root.
func repoFile(t *testing.T, rel string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(data)
}

// TestMarkersMatchCreepPrompts pins every text the stub dispatches on to the
// prompt, probe or renderer that writes it, so a prompt change that would
// leave the stub answering the wrong rule fails here, not in make gifs.
func TestMarkersMatchCreepPrompts(t *testing.T) {
	cases := []struct {
		marker string
		files  []string
	}{
		{"This is an automated setup check", []string{"internal/models/canary.go"}},
		{"You control a code-review agent", []string{"internal/calibrate/prompts/tools.txt"}},
		{"Show me what is inside the file ", []string{"internal/calibrate/probe.go"}},
		{"Which files are in the directory ", []string{"internal/calibrate/probe.go"}},
		{"Where is the function ", []string{"internal/calibrate/probe.go"}},
		{" used in the code?", []string{"internal/calibrate/probe.go"}},
		{"Question: what string is assigned to ", []string{"internal/calibrate/probe.go"}},
		{"short pseudocode program", []string{"internal/calibrate/prompts/task.txt"}},
		{`"FILE %d (%s, %d lines):\n"`, []string{"internal/discover/render.go"}},
		{`"HYPOTHESIS: %s, source line %d, sink line %d\n"`, []string{"internal/reader/render.go"}},
		{`"CODE:\n"`, []string{"internal/reader/render.go"}},
	}
	for _, s := range taskSinks {
		cases = append(cases, struct {
			marker string
			files  []string
		}{s.call, []string{"internal/calibrate/prompts/task.txt"}})
	}
	for _, tc := range cases {
		for _, f := range tc.files {
			if !strings.Contains(repoFile(t, f), tc.marker) {
				t.Errorf("%s no longer holds %q: update the stub model to the new prompt", f, tc.marker)
			}
		}
	}
}

// TestMarkersCatchADriftedPrompt proves the check above can fail: a prompt
// reworded away from the marker no longer matches.
func TestMarkersCatchADriftedPrompt(t *testing.T) {
	prompt := repoFile(t, "internal/calibrate/prompts/task.txt")
	reworded := strings.ReplaceAll(prompt, "short pseudocode program", "brief program")
	if strings.Contains(reworded, "short pseudocode program") {
		t.Fatal("the reworded prompt still holds the marker")
	}
	if _, err := answer(reworded); err == nil {
		t.Fatal("the stub answered a prompt whose marker is gone; it must refuse it")
	}
}
