package models

import (
	"bytes"
	"encoding/json"
)

// Rejection is why Complete rejected a reply: a closed set, so a caller
// can count and print it with no text of the reply (#827).
type Rejection uint8

// The reasons, in the order a caller prints them.
const (
	RejectedNotJSON Rejection = iota // broken or empty output
	RejectedCutOff                   // stopped at the output cap, or JSON that ends early
	RejectedRefusal                  // the API marked it a refusal
	RejectedProse                    // text with no JSON object: possibly a refusal
	RejectedSchema                   // JSON that is not the output asked for
	Rejections                       // how many reasons there are
)

// rejectionOf names why r, rejected with reason, is invalid. Prose is text
// with no "{" at all: refusal phrases vary by model and language, so none
// is matched, and prose that quotes a brace counts as broken JSON rather
// than as a refusal it may not be.
func rejectionOf(r reply, reason string) Rejection {
	text := bytes.TrimSpace(r.content)
	if r.problem == reasonNoTool {
		text = bytes.TrimSpace([]byte(r.prose))
	}
	switch {
	case reason == reasonTruncated, reason == reasonCutJSON:
		return RejectedCutOff
	case reason == reasonRefused:
		return RejectedRefusal
	case len(text) == 0:
		return RejectedNotJSON
	case json.Valid(text):
		return RejectedSchema
	case !bytes.ContainsRune(text, '{'):
		return RejectedProse
	}
	return RejectedNotJSON
}
