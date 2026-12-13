package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"
)

// files is what collect finds: the main session files, and the subagent
// conversation files by the directory they sit in, chats/<parent id>/.
type files struct {
	mains []string
	subs  map[string][]string
}

// collect reads every session under root, in lexical order: one row per
// main session, with its subagents' bills added.
func collect(root string) ([]sample, error) {
	found, err := find(root)
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", root, err)
	}
	var rows []sample
	for _, path := range found.mains {
		s, ok, err := readMain(path, found.subs)
		if err != nil {
			return nil, err
		}
		if ok {
			rows = append(rows, s)
		}
	}
	if len(found.subs) > 0 {
		return nil, fmt.Errorf("%d subagent directories match no session; their bills would be lost", len(found.subs))
	}
	if len(rows) == 0 {
		return nil, errors.New("no billed session found: run creep scans with the gemini preset and this GEMINI_CLI_HOME first")
	}
	return rows, nil
}

// find walks root without following links and stops past maxSessions
// files. A legacy .json session that the CLI rewrote as .jsonl is read
// once, from the .jsonl.
func find(root string) (files, error) {
	found := files{subs: map[string][]string{}}
	seen := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		main, sub := isMainFile(path, d), isSubagentFile(path, d)
		if !main && !sub {
			return nil
		}
		if seen == maxSessions {
			return fmt.Errorf("more than %d session files", maxSessions)
		}
		seen++
		if main {
			found.mains = append(found.mains, path)
		} else {
			found.subs[filepath.Dir(path)] = append(found.subs[filepath.Dir(path)], path)
		}
		return nil
	})
	mains := map[string]bool{}
	for _, p := range found.mains {
		mains[p] = true
	}
	found.mains = slices.DeleteFunc(found.mains, func(p string) bool {
		return strings.HasSuffix(p, ".json") && mains[p+"l"]
	})
	return found, err
}

// readMain reads one main session and adds the bills of its subagents,
// removing their directory from subs.
func readMain(path string, subs map[string][]string) (sample, bool, error) {
	data, err := readFile(path)
	if err != nil {
		return sample{}, false, wrapSession(path, err)
	}
	s, id, ok, err := parseSession(data)
	if err != nil {
		return sample{}, false, wrapSession(path, err)
	}
	if id == "" {
		return s, ok, nil
	}
	dir := filepath.Join(filepath.Dir(path), sanitizeID(id))
	for _, sub := range subs[dir] {
		if err := addSubagentFile(&s, sub); err != nil {
			return sample{}, false, err
		}
	}
	delete(subs, dir)
	return s, ok, nil
}

func addSubagentFile(s *sample, path string) error {
	data, err := readFile(path)
	if err != nil {
		return wrapSession(path, err)
	}
	sub, _, _, err := parseSession(data)
	if err != nil {
		return wrapSession(path, err)
	}
	return wrapSession(path, s.addBill(sub.billedIn, sub.billedOut))
}

// wrapSession names the file an error is about, never its content.
func wrapSession(path string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("session %q: %w", path, err)
}

// isMainFile reports whether d is a regular chats/session-*.jsonl file, or
// a legacy chats/session-*.json; links and special files are never read.
func isMainFile(path string, d fs.DirEntry) bool {
	name := d.Name()
	return d.Type().IsRegular() &&
		filepath.Base(filepath.Dir(path)) == "chats" &&
		strings.HasPrefix(name, "session-") &&
		(strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, ".json"))
}

// isSubagentFile reports whether d is a regular chats/<parent id>/*.jsonl
// file, a subagent's conversation.
func isSubagentFile(path string, d fs.DirEntry) bool {
	return d.Type().IsRegular() &&
		filepath.Base(filepath.Dir(filepath.Dir(path))) == "chats" &&
		strings.HasSuffix(d.Name(), ".jsonl")
}

// sanitizeID names the directory of a session's subagents as the CLI does
// (sanitizeFilenamePart): every UTF-16 unit outside [A-Za-z0-9_-] becomes
// "_", so the name can never hold a separator or "..".
func sanitizeID(id string) string {
	var b strings.Builder
	for _, u := range utf16.Encode([]rune(id)) {
		c := rune(u)
		if c < 0x80 && (nameByte(c) || c >= 'A' && c <= 'Z' || c == '_') && c != '.' {
			b.WriteRune(c)
			continue
		}
		b.WriteByte('_')
	}
	return b.String()
}

// readFile reads a file of at most maxFileBytes. A larger one is an
// error, not a skip: its bill would be lost from the sample unseen.
func readFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, fmt.Errorf("larger than %d bytes", maxFileBytes)
	}
	return data, nil
}
