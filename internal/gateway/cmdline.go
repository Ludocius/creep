package gateway

import (
	"fmt"
	"path/filepath"
	"strings"
)

// shellOnly are characters that mean something to a shell. creep runs no
// shell, so outside quotes they are refused rather than passed on literally:
// a user writing "claude -p | jq" must learn it does not pipe.
const shellOnly = "$`|;&<>()*?~#{}[]!"

// splitCommandLine splits a command line into argv without a shell. Space
// and tab separate arguments; '...' and "..." group text literally, with no
// escapes or expansion, and "" is an empty argument (claude --tools "").
// Control characters, shell syntax outside quotes and unterminated quotes
// are errors.
func splitCommandLine(s string) ([]string, error) {
	if len(s) > maxCommandBytes {
		return nil, fmt.Errorf("%w: command line over %d bytes", ErrCommand, maxCommandBytes)
	}
	var argv []string
	var cur strings.Builder
	inArg, quote := false, rune(0)
	for _, r := range s {
		switch {
		case r < ' ' && r != '\t', r == 0x7f:
			return nil, fmt.Errorf("%w: control character in command line", ErrCommand)
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '\'' || r == '"':
			quote, inArg = r, true
		case r == ' ' || r == '\t':
			if inArg {
				argv, inArg = append(argv, cur.String()), false
				cur.Reset()
			}
		case strings.ContainsRune(shellOnly, r):
			return nil, fmt.Errorf("%w: %q is shell syntax and creep runs no shell; quote it to pass it literally", ErrCommand, r)
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	return finishArgv(argv, cur.String(), inArg, quote)
}

func finishArgv(argv []string, last string, inArg bool, quote rune) ([]string, error) {
	if quote != 0 {
		return nil, fmt.Errorf("%w: unterminated quote", ErrCommand)
	}
	if inArg {
		argv = append(argv, last)
	}
	switch {
	case len(argv) == 0 || argv[0] == "":
		return nil, fmt.Errorf("%w: empty command", ErrCommand)
	case len(argv) > maxCommandArgs:
		return nil, fmt.Errorf("%w: more than %d arguments", ErrCommand, maxCommandArgs)
	}
	return argv, nil
}

// batchSpecial are characters cmd.exe reinterprets in the arguments of a
// .cmd or .bat program even when Go quotes them: %VAR% expands, ^ escapes
// and is dropped, | & < > split the command, ! expands under delayed
// expansion, and " toggles cmd.exe's quoting so the rest is unprotected.
// An npm shim forwards %* as cmd.exe parsed it, so such an argument would
// not reach the CLI byte for byte (#418).
const batchSpecial = "%^&|<>!\""

// checkBatchArgs refuses, for a .cmd or .bat program, a program path or an
// argument holding a character of batchSpecial: cmd.exe reparses the path
// too. Windows strips trailing dots and spaces from a file name, so
// "p.cmd." and "p.cmd " are shims as well. Other programs get argv as split.
func checkBatchArgs(path string, args []string) error {
	ext := strings.ToLower(filepath.Ext(strings.TrimRight(path, ". ")))
	if ext != ".cmd" && ext != ".bat" {
		return nil
	}
	if i := strings.IndexAny(path, batchSpecial); i >= 0 {
		return fmt.Errorf("%w: the %s program's path holds %q, which cmd.exe reinterprets; install the CLI under a path without it", ErrCommand, ext, path[i])
	}
	for _, a := range args {
		if i := strings.IndexAny(a, batchSpecial); i >= 0 {
			return fmt.Errorf("%w: an argument holds %q, which cmd.exe reinterprets in the %s program %q; run the CLI's .exe or drop the character", ErrCommand, a[i], ext, filepath.Base(path))
		}
	}
	return nil
}
