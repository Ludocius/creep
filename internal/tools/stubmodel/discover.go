package main

import (
	"fmt"
	"strings"
)

// maxItemsPerFile is the discovery prompt's limit on entries, sinks and
// auth spans per file.
const maxItemsPerFile = 12

// section is one FILE section of a discovery request.
type section struct {
	num   int
	lines []string
}

// fileSections parses the "FILE <n> (...)" sections of a discovery request.
func fileSections(prompt string) []section {
	var secs []section
	for _, line := range strings.Split(prompt, "\n") {
		var n int
		if _, err := fmt.Sscanf(line, "FILE %d (", &n); err == nil && strings.HasPrefix(line, "FILE ") {
			secs = append(secs, section{num: n})
			continue
		}
		if _, text, ok := strings.Cut(line, "| "); ok && len(secs) > 0 {
			last := &secs[len(secs)-1]
			last.lines = append(last.lines, text)
		}
	}
	return secs
}

// entryMarkers are route declarations: Flask decorators and Express routes.
var entryMarkers = []string{"@app.get(", "@app.post(", "@app.route(", ".get(\"/", ".post(\"/"}

// sinkMarkers are well-known dangerous calls and the discovery kind of each.
var sinkMarkers = []struct{ call, kind string }{
	{".execute(", "sql"},
	{"subprocess.", "shell"},
	{"os.system(", "shell"},
	{"eval(", "code_eval"},
	{"pickle.loads(", "deserialize"},
	{"open(", "file"},
	{"fs.readFile(", "file"},
	{"requests.get(", "http_client"},
	{"render_template_string(", "template"},
}

type entry struct {
	File  int    `json:"file"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Kind  string `json:"kind"`
}

type sink struct {
	File  int    `json:"file"`
	Line  int    `json:"line"`
	Kind  string `json:"kind"`
	Entry int    `json:"entry"`
}

type discovery struct {
	Entries []entry `json:"entries"`
	Sinks   []sink  `json:"sinks"`
	Auth    []entry `json:"auth"`
}

// discover lists every route and sink line; a sink belongs to the last
// route declared above it in the same file.
func discover(secs []section) discovery {
	d := discovery{Entries: []entry{}, Sinks: []sink{}, Auth: []entry{}}
	for _, s := range secs {
		items, current := 0, -1
		for i, text := range s.lines {
			if items == maxItemsPerFile {
				break
			}
			line := i + 1
			if hasAny(text, entryMarkers) {
				current = len(d.Entries)
				d.Entries = append(d.Entries, entry{File: s.num, Start: line, End: min(line+1, len(s.lines)), Kind: "http"})
				items++
				continue
			}
			if kind := sinkKind(text); kind != "" {
				d.Sinks = append(d.Sinks, sink{File: s.num, Line: line, Kind: kind, Entry: current})
				items++
			}
		}
	}
	return d
}

func hasAny(text string, markers []string) bool {
	for _, m := range markers {
		if strings.Contains(text, m) {
			return true
		}
	}
	return false
}

func sinkKind(text string) string {
	for _, s := range sinkMarkers {
		if strings.Contains(text, s.call) {
			return s.kind
		}
	}
	return ""
}
