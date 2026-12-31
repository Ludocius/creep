package cli

import (
	"bytes"
	"io"
	"os"
	"testing"
)

// TestTermStyle: what turns the terminal look off, and what only drops its
// color or its Unicode marks (#809).
func TestTermStyle(t *testing.T) {
	full := termInfo{tty: true, ansi: true}
	tests := []struct {
		name string
		info termInfo
		env  map[string]string
		want termStyle
	}{
		{"terminal", full, map[string]string{"TERM": "xterm", "LANG": "en_US.UTF-8"}, termStyle{tty: true, live: true, color: true, unicode: true, width: 80}},
		{"no terminal", termInfo{}, map[string]string{"LANG": "C"}, termStyle{width: 80}},
		{"no ANSI", termInfo{tty: true, utf8: true}, nil, termStyle{tty: true, unicode: true, width: 80}},
		{"TERM=dumb", full, map[string]string{"TERM": "dumb"}, termStyle{tty: true, width: 80}},
		{"CI", full, map[string]string{"CI": "true"}, termStyle{tty: true, ci: true, width: 80}},
		{"CI provider", full, map[string]string{"GITHUB_ACTIONS": "true", "CI": "false"}, termStyle{tty: true, ci: true, width: 80}},
		{"NO_COLOR", full, map[string]string{"NO_COLOR": "1"}, termStyle{tty: true, live: true, width: 80}},
		{"LC_ALL wins over LANG", full, map[string]string{"LC_ALL": "C", "LANG": "en_US.UTF-8"}, termStyle{tty: true, live: true, color: true, width: 80}},
		{"COLUMNS", full, map[string]string{"COLUMNS": "120"}, termStyle{tty: true, live: true, color: true, width: 120}},
		{"hostile COLUMNS", full, map[string]string{"COLUMNS": "-1"}, termStyle{tty: true, live: true, color: true, width: 80}},
		{"the terminal's own width wins", termInfo{tty: true, ansi: true, width: 132}, map[string]string{"COLUMNS": "70"}, termStyle{tty: true, live: true, color: true, width: 132}},
		{"absurd own width", termInfo{tty: true, width: 60000}, nil, termStyle{tty: true, width: maxColumns}},
		{"huge COLUMNS", full, map[string]string{"COLUMNS": "999999999999"}, termStyle{tty: true, live: true, color: true, width: 80}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := scanDeps{terminal: func(io.Writer) termInfo { return tt.info }, getenv: ciEnv(tt.env)}
			if got := d.termStyle(nil); got != tt.want {
				t.Errorf("style %+v, want %+v", got, tt.want)
			}
		})
	}
}

// A pipe, a nil file and a buffer never get ANSI sequences.
func TestDetectTerminalNotATerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	null, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	for name, out := range map[string]io.Writer{"null device": null, "buffer": &bytes.Buffer{}, "pipe": w, "nil file": (*os.File)(nil)} {
		if got := detectTerminal(out); got != (termInfo{}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
