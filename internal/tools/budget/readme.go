package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
)

// maxReadmeLines keeps README.md a front page: what creep does, install,
// quick start and links. Details live in the wiki, so a README that grows
// past the cap is a sign a section belongs there instead.
const maxReadmeLines = 160

func readmeProblems(cfg config) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(cfg.root, "README.md"))
	if err != nil {
		return nil, fmt.Errorf("read README.md: %w", err)
	}
	return checkCap("README.md", int64(countLines(data)), maxReadmeLines, "lines"), nil
}

// countLines counts lines as wc -l does, plus a last line with no newline.
func countLines(data []byte) int {
	n := bytes.Count(data, []byte("\n"))
	if len(data) > 0 && data[len(data)-1] != '\n' {
		n++
	}
	return n
}
