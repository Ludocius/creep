package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxFileBytes = 32 << 20 // a session larger than this is skipped, not read
	maxSessions  = 100_000
)

// header is the CSV preamble and the columns readBillSamples in
// internal/gateway/command_usage_test.go reads.
const header = `# Billed tokens of gemini preset calls made by creep runs, read from the
# Gemini CLI's session records under GEMINI_CLI_HOME (make
# command-usage-gemini, #560). Numbers only: the bytes sent (user turn) and
# received (model text) and the provider's billed input (input, cached
# included, plus tool-use prompt) and output (thoughts included) tokens.
model,stdin_bytes,stdout_bytes,billed_input,billed_output
`

func main() {
	home := flag.String("home", "", "the Gemini CLI home creep ran the gemini preset with (GEMINI_CLI_HOME)")
	out := flag.String("out", "", "CSV file to write; standard output when empty")
	flag.Parse()
	os.Exit(run(*home, *out, os.Stdout, os.Stderr))
}

// run returns 0 when the CSV was written and 2 when it could not be.
func run(home, out string, stdout, stderr io.Writer) int {
	if home == "" {
		fmt.Fprintln(stderr, "commandusage: -home is required (the GEMINI_CLI_HOME creep used)")
		return 2
	}
	rows, err := collect(filepath.Join(home, ".gemini", "tmp"))
	if err != nil {
		fmt.Fprintf(stderr, "commandusage: %v\n", err)
		return 2
	}
	var buf bytes.Buffer
	buf.WriteString(header)
	for _, r := range rows {
		fmt.Fprintf(&buf, "%s,%d,%d,%d,%d\n", r.model, r.sent, r.received, r.billedIn, r.billedOut)
	}
	if out == "" {
		_, err = stdout.Write(buf.Bytes())
	} else {
		err = os.WriteFile(out, buf.Bytes(), 0o600)
	}
	if err != nil {
		fmt.Fprintf(stderr, "commandusage: write %q: %v\n", out, err)
		return 2
	}
	return 0
}

// collect reads every session file under root, in lexical order.
func collect(root string) ([]sample, error) {
	var rows []sample
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !isSessionFile(path, d) {
			return nil
		}
		if len(rows) == maxSessions {
			return fmt.Errorf("more than %d sessions", maxSessions)
		}
		s, ok, err := readSession(path)
		if err != nil {
			return fmt.Errorf("session %q: %w", path, err)
		}
		if ok {
			rows = append(rows, s)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", root, err)
	}
	if len(rows) == 0 {
		return nil, errors.New("no billed session found: run creep scans with the gemini preset and this GEMINI_CLI_HOME first")
	}
	return rows, nil
}

// isSessionFile reports whether d is a regular chats/session-*.json file;
// links and special files are never read.
func isSessionFile(path string, d fs.DirEntry) bool {
	name := d.Name()
	return d.Type().IsRegular() &&
		filepath.Base(filepath.Dir(path)) == "chats" &&
		strings.HasPrefix(name, "session-") && strings.HasSuffix(name, ".json")
}

// readSession reads one session file. ok is false for a file too large to
// read or a session with no billed turn.
func readSession(path string) (sample, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return sample{}, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return sample{}, false, err
	}
	if len(data) > maxFileBytes {
		return sample{}, false, nil
	}
	return parseSession(data)
}
