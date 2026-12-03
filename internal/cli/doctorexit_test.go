package cli

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
)

// Acceptance (#418): creep doctor names gemini's documented exit statuses
// next to the number, leaves every other status and error as it was, and
// returns the same exit code either way. The printed line stays escaped.
func TestExplainCLIExit(t *testing.T) {
	exit := func(code int) error {
		return fmt.Errorf("tool canary: gateway call 1: %w", &gateway.CommandExitError{Code: code})
	}
	tests := []struct {
		name    string
		program string
		err     error
		want    string // "" means the message is unchanged
	}{
		{"gemini auth", "gemini", exit(41), "(gemini exit 41: authentication failed: declare GEMINI_API_KEY"},
		{"gemini untrusted", "gemini", exit(55), "(gemini exit 55: the working folder is untrusted: keep the gemini preset's --skip-trust"},
		{"gemini unknown status", "gemini", exit(1), ""},
		{"gemini killed", "gemini", exit(-1), ""},
		{"other cli, same status", "claude", exit(41), ""},
		{"http model", "", exit(41), ""},
		{"not an exit", "gemini", gateway.ErrCommandTimeout, ""},
		{"control characters kept escaped", "gemini", fmt.Errorf("\x1b[2J: %w", exit(41)), `\x1b[2J`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := explainCLIExit(tt.program, tt.err)
			if !errors.Is(got, tt.err) || failureCode(got) != failureCode(tt.err) {
				t.Fatalf("explainCLIExit changed the error chain or exit code: %v", got)
			}
			if failureCode(got) != exitcode.ModelOrSandbox {
				t.Errorf("exit code = %d, want %d", failureCode(got), exitcode.ModelOrSandbox)
			}
			var out bytes.Buffer
			printError(&out, "creep doctor: tool canary", got)
			line := out.String()
			if strings.ContainsRune(line, '\x1b') {
				t.Errorf("unescaped control character in %q", line)
			}
			if tt.want == "" {
				if got.Error() != tt.err.Error() {
					t.Errorf("message = %q, want it unchanged", got)
				}
				return
			}
			if !strings.Contains(line, tt.want) {
				t.Errorf("printed %q, want it to contain %q", line, tt.want)
			}
		})
	}
}
