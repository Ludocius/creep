package discover

import (
	"bytes"
	_ "embed" // the request signs are data in requests.txt
	"fmt"
	"strings"
	"sync"
)

const (
	// maxRequestSigns bounds the table, because hasRequestSign searches each
	// file once per sign. Past it no scan starts; the tests of the embedded
	// table fail first.
	maxRequestSigns = 512
	minRequestSign  = 3
	maxRequestSign  = 64
)

//go:embed requests.txt
var requestData string

// loadRequestSigns parses the embedded table once.
var loadRequestSigns = sync.OnceValues(func() ([]requestSign, error) { return parseRequestSigns(requestData) })

// requestSign is one row: its bytes, and whether it may follow an
// identifier byte, as a suffix of a longer name.
type requestSign struct {
	text     []byte
	anywhere bool
}

// parseRequestSigns reads one sign per line. "#" alone or with a blank
// opens a comment, so Rust's "#[get(" is a sign.
func parseRequestSigns(data string) ([]requestSign, error) {
	var signs []requestSign
	for i, line := range strings.Split(data, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || line == "#" || strings.HasPrefix(line, "# ") {
			continue
		}
		line, anywhere := strings.CutPrefix(line, "*")
		if len(line) < minRequestSign || len(line) > maxRequestSign || strings.ContainsAny(line, " \t") {
			return nil, fmt.Errorf("requests.txt line %d: want %d to %d bytes and no blank", i+1, minRequestSign, maxRequestSign)
		}
		signs = append(signs, requestSign{text: []byte(line), anywhere: anywhere || !isIdentByte(line[0])})
	}
	if len(signs) == 0 || len(signs) > maxRequestSigns {
		return nil, fmt.Errorf("requests.txt: %d signs, want 1 to %d", len(signs), maxRequestSigns)
	}
	return signs, nil
}

// hasRequestSign reports whether text holds a sign. Each sign is one
// forward search, so work is linear in the text times the table.
func hasRequestSign(signs []requestSign, text []byte) bool {
	for _, sign := range signs {
		for at := 0; ; {
			i := bytes.Index(text[at:], sign.text)
			if i < 0 {
				break
			}
			at += i
			if at == 0 || sign.anywhere || !isIdentByte(text[at-1]) {
				return true
			}
			at += len(sign.text)
		}
	}
	return false
}

// fromOutside reports whether an entry of kind k receives data another
// party sent. The zero kind and a name the model made up are not one.
func (k EntryKind) fromOutside() bool {
	return k == EntryHTTP || k == EntryRPC || k == EntryMessage
}

// NoRequest reports whether creep read the whole file id and saw nothing in
// it that handles a request: no request sign and no http, rpc or message
// entry in any sample. A file discovery did not read in full, or does not
// know, is never one.
func (r Result) NoRequest(id FileID) bool {
	return uint64(id) < uint64(len(r.Files)) && r.Files[id].Coverage == CoverageReadFull && !r.Files[id].Requests
}
