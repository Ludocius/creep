package main

import (
	"fmt"
	"io"
	"io/fs"
	"strings"
)

// maxDocBytes bounds every file the doc lint reads; the largest doc is a
// fraction of it, so a file at the cap is a problem, not a truncated read.
const maxDocBytes = 1 << 20

// rootDocs are the top-level documents the lint covers besides docs/**/*.md.
var rootDocs = []string{"README.md", "AGENTS.md", "CONTRIBUTING.md", "SECURITY.md", "GOVERNANCE.md"}

// loadDocs reads the root documents and every Markdown file under docs/.
func loadDocs(fsys fs.FS) (map[string]string, error) {
	names := append([]string(nil), rootDocs...)
	err := fs.WalkDir(fsys, "docs", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() && strings.HasSuffix(p, ".md") {
			names = append(names, p)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk docs: %w", err)
	}
	docs := make(map[string]string, len(names))
	for _, name := range names {
		data, err := readBoundedFile(fsys, name)
		if err != nil {
			return nil, err
		}
		docs[name] = string(data)
	}
	return docs, nil
}

// readBoundedFile opens name only if it and every directory on its path is a
// plain file or directory, never a link or a FIFO, and reads at most the cap.
func readBoundedFile(fsys fs.FS, name string) ([]byte, error) {
	if plainKind(fsys, name) != plainFile {
		return nil, fmt.Errorf("read %s: not a regular file", name)
	}
	f, err := fsys.Open(name)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxDocBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", name, err)
	}
	if len(data) > maxDocBytes {
		return nil, fmt.Errorf("read %s: over %d bytes", name, maxDocBytes)
	}
	return data, nil
}

func docExists(fsys fs.FS, name string) bool {
	return plainKind(fsys, name) != notPlain
}

type pathKind int

const (
	notPlain pathKind = iota
	plainFile
	plainDir
)

// plainKind Lstats every component of name, so a link or a special file
// anywhere on the path is notPlain.
func plainKind(fsys fs.FS, name string) pathKind {
	parts := strings.Split(name, "/")
	for i := range parts {
		info, err := fs.Lstat(fsys, strings.Join(parts[:i+1], "/"))
		if err != nil {
			return notPlain
		}
		switch {
		case info.IsDir():
			continue
		case info.Mode().IsRegular() && i == len(parts)-1:
			return plainFile
		default:
			return notPlain
		}
	}
	return plainDir
}
