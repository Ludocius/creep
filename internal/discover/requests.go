package discover

import (
	"bytes"
	_ "embed" // the request signs are data in requests.txt
	"fmt"
	"strings"
	"sync"
)

const (
	maxRequestSigns = 256
	minRequestSign  = 4
	maxRequestSign  = 64
)

//go:embed requests.txt
var requestData string

// loadRequestSigns parses the embedded table once.
var loadRequestSigns = sync.OnceValues(func() ([][]byte, error) { return parseRequestSigns(requestData) })

// parseRequestSigns reads one sign per line. "#" alone or with a blank
// opens a comment, so Rust's "#[get(" is a sign.
func parseRequestSigns(data string) ([][]byte, error) {
	var signs [][]byte
	for i, line := range strings.Split(data, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" || line == "#" || strings.HasPrefix(line, "# ") {
			continue
		}
		if len(line) < minRequestSign || len(line) > maxRequestSign || strings.ContainsAny(line, " \t") {
			return nil, fmt.Errorf("requests.txt line %d: want %d to %d bytes and no blank", i+1, minRequestSign, maxRequestSign)
		}
		signs = append(signs, []byte(line))
	}
	if len(signs) == 0 || len(signs) > maxRequestSigns {
		return nil, fmt.Errorf("requests.txt: %d signs, want 1 to %d", len(signs), maxRequestSigns)
	}
	return signs, nil
}

// hasRequestSign reports whether text holds a sign. Each sign is one
// forward search, so work is linear in the text times the table.
func hasRequestSign(signs [][]byte, text []byte) bool {
	for _, sign := range signs {
		for at := 0; ; {
			i := bytes.Index(text[at:], sign)
			if i < 0 {
				break
			}
			at += i
			if at == 0 || !isIdentByte(sign[0]) || !isIdentByte(text[at-1]) {
				return true
			}
			at += len(sign)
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
