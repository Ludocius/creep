package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	maxFileBytes = 32 << 20 // a session larger than this is refused unread
	maxSessions  = 100_000
)

// header is the CSV preamble, which names the CLI version and the days
// the sessions started, as claude-code.csv does, and the columns
// readBillSamples in internal/gateway/command_usage_test.go reads.
func header(cli string, rows []sample) string {
	from, to := dayRange(rows)
	return fmt.Sprintf(`# Billed tokens of gemini preset calls made by creep runs, read from the
# Gemini CLI's session records under GEMINI_CLI_HOME (Gemini CLI %s,
# %s to %s, make command-usage-gemini, #560). Numbers only: the bytes sent
# (user turn) and received (model text) and the provider's billed input
# (input, cached included, plus tool-use prompt) and output (thoughts
# included) tokens. Not counted, so the bills may be low: calls the CLI
# makes but records in no session file (checkNextSpeaker and similar),
# attempts it discards before recording tokens (InvalidStreamError
# retries) and turns a rewind removes.
model,stdin_bytes,stdout_bytes,billed_input,billed_output
`, cli, from, to)
}

// dayRange is the first and last day a session started, or "unknown" when
// no session recorded a day.
func dayRange(rows []sample) (from, to string) {
	for _, r := range rows {
		if r.day == "" {
			continue
		}
		if from == "" || r.day < from {
			from = r.day
		}
		to = max(to, r.day)
	}
	if from == "" {
		return "unknown", "unknown"
	}
	return from, to
}

// validCLI reports whether v is a version string the header may carry:
// 1 to 32 bytes of letters, digits, dots and dashes.
func validCLI(v string) bool {
	if v == "" || len(v) > 32 {
		return false
	}
	for _, c := range v {
		if !nameByte(c) && (c < 'A' || c > 'Z') {
			return false
		}
	}
	return true
}

func main() {
	home := flag.String("home", "", "the Gemini CLI home creep ran the gemini preset with (GEMINI_CLI_HOME)")
	cli := flag.String("cli", "", "the Gemini CLI version that ran the sessions (gemini --version)")
	out := flag.String("out", "", "CSV file to write; standard output when empty")
	flag.Parse()
	os.Exit(run(*home, *cli, *out, os.Stdout, os.Stderr))
}

// run returns 0 when the CSV was written and 2 when it could not be.
func run(home, cli, out string, stdout, stderr io.Writer) int {
	if home == "" {
		fmt.Fprintln(stderr, "commandusage: -home is required (the GEMINI_CLI_HOME creep used)")
		return 2
	}
	if !validCLI(cli) {
		fmt.Fprintln(stderr, "commandusage: -cli must be the Gemini CLI version, 1 to 32 letters, digits, dots or dashes")
		return 2
	}
	rows, err := collect(filepath.Join(home, ".gemini", "tmp"))
	if err != nil {
		fmt.Fprintf(stderr, "commandusage: %v\n", err)
		return 2
	}
	var buf bytes.Buffer
	buf.WriteString(header(cli, rows))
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
