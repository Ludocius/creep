package termview

import (
	"bytes"
	"io"
	"os"
	"testing"
)

// TestStyle: what turns the terminal look off, and what only drops its
// color or its Unicode marks (#809).
func TestStyle(t *testing.T) {
	full := Info{TTY: true, ANSI: true}
	tests := []struct {
		name string
		info Info
		env  map[string]string
		want Style
	}{
		{"terminal", full, map[string]string{"TERM": "xterm", "LANG": "en_US.UTF-8"}, Style{TTY: true, Live: true, Color: true, Unicode: true, Width: 80}},
		{"no terminal", Info{}, map[string]string{"LANG": "C"}, Style{Width: 80}},
		{"no ANSI", Info{TTY: true, UTF8: true}, nil, Style{TTY: true, Unicode: true, Width: 80}},
		{"TERM=dumb", full, map[string]string{"TERM": "dumb"}, Style{TTY: true, Width: 80}},
		{"CI", full, map[string]string{"CI": "true"}, Style{TTY: true, CI: true, Width: 80}},
		{"CI provider", full, map[string]string{"GITHUB_ACTIONS": "true", "CI": "false"}, Style{TTY: true, CI: true, Width: 80}},
		{"NO_COLOR", full, map[string]string{"NO_COLOR": "1"}, Style{TTY: true, Live: true, Width: 80}},
		{"LC_ALL wins over LANG", full, map[string]string{"LC_ALL": "C", "LANG": "en_US.UTF-8"}, Style{TTY: true, Live: true, Color: true, Width: 80}},
		{"COLUMNS", full, map[string]string{"COLUMNS": "120"}, Style{TTY: true, Live: true, Color: true, Width: 120}},
		{"hostile COLUMNS", full, map[string]string{"COLUMNS": "-1"}, Style{TTY: true, Live: true, Color: true, Width: 80}},
		{"the terminal's own width wins", Info{TTY: true, ANSI: true, Width: 132}, map[string]string{"COLUMNS": "70"}, Style{TTY: true, Live: true, Color: true, Width: 132}},
		{"absurd own width", Info{TTY: true, Width: 60000}, nil, Style{TTY: true, Width: maxColumns}},
		{"huge COLUMNS", full, map[string]string{"COLUMNS": "999999999999"}, Style{TTY: true, Live: true, Color: true, Width: 80}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NewStyle(tt.info, func(name string) string { return tt.env[name] }); got != tt.want {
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
		if got := Detect(out); got != (Info{}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
