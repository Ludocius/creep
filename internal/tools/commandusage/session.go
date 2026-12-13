package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// maxTurnTokens bounds every token count of a turn and a session's sums,
// so a planted record cannot overflow even a 32-bit int (three counts of
// at most 2^28 add to less than 2^31) or pass as a real bill.
const maxTurnTokens = 1 << 28

// sample is one call: the bytes creep sent and received and the tokens
// the provider billed.
type sample struct {
	model               string
	day                 string // YYYY-MM-DD the session started, or ""
	sent, received      int
	billedIn, billedOut int
}

// tokens is the CLI's summary of a turn's usage metadata: input is
// promptTokenCount, which includes cached; output excludes thoughts.
type tokens struct {
	Input, Output, Cached, Thoughts, Tool int
}

// UnmarshalJSON reads only the exact keys the CLI writes: encoding/json
// would also match "Input" or "INPUT", which the CLI never reads, so a
// case variant is ignored (and a turn left with no input is refused by
// bill). A count that is not an integer is an error.
func (t *tokens) UnmarshalJSON(data []byte) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	for key, dst := range map[string]*int{
		"input": &t.Input, "output": &t.Output, "cached": &t.Cached,
		"thoughts": &t.Thoughts, "tool": &t.Tool,
	} {
		raw, ok := fields[key]
		if !ok {
			continue
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return fmt.Errorf("token count %q is not an integer", key)
		}
	}
	return nil
}

// parseSession sums one session file. The first user turn that is not the
// CLI's own context block is what creep sent; the context block the CLI
// records first (<session_context>, <hook_context>) is its overhead, billed
// like the rest. The model turns' text is what the CLI printed, and every
// model turn's tokens are billed, since a call the CLI answers in several
// internal turns is billed for each. ok is false for a session with no
// user turn or no billed model turn, such as one that failed before the
// model answered. id is the session id its subagents' directory is named
// after.
func parseSession(data []byte) (s sample, id string, ok bool, err error) {
	c, err := readConversation(data)
	if err != nil {
		return sample{}, "", false, err
	}
	s.day = startDay(c.startTime)
	sent, billed := false, false
	for _, m := range c.messages() {
		text, err := textOf(m.Content)
		if err != nil {
			return sample{}, "", false, err
		}
		switch m.Type {
		case "user":
			if !sent && !cliContext(text) {
				s.sent, sent = len(text), true
			}
		case "gemini":
			if err := s.bill(m.Tokens); err != nil {
				return sample{}, "", false, err
			}
			s.received += len(text)
			billed = billed || m.Tokens != nil
			if s.model == "" {
				s.model = modelName(m.Model)
			}
		}
	}
	return s, c.sessionID, sent && billed, nil
}

// cliContext reports whether a user turn is a block the CLI adds itself,
// not the prompt creep sent (isIgnoredUserContent in 0.70.0).
func cliContext(text string) bool {
	t := strings.TrimSpace(text)
	return strings.HasPrefix(t, "<session_context>") || strings.HasPrefix(t, "<hook_context>")
}

// bill adds one model turn's tokens; a count below zero or past
// maxTurnTokens is an error, not a sample.
func (s *sample) bill(t *tokens) error {
	if t == nil {
		return nil
	}
	// A billed turn always has prompt tokens: zero means the CLI renamed
	// its fields, and counting it would understate the bill.
	if t.Input == 0 {
		return errors.New("model turn tokens hold no input count; the session layout may have changed")
	}
	for _, v := range []int{t.Input, t.Output, t.Cached, t.Thoughts, t.Tool} {
		if v < 0 || v > maxTurnTokens {
			return fmt.Errorf("token count %d out of range", v)
		}
	}
	return s.addBill(t.Input+t.Tool, t.Output+t.Thoughts)
}

// addBill adds billed tokens, refusing a session total past maxTurnTokens.
// A subagent's conversation is added to its parent session this way: the
// provider bills it for the call, though creep never saw its text.
func (s *sample) addBill(in, out int) error {
	in, out = s.billedIn+in, s.billedOut+out
	if in > maxTurnTokens || out > maxTurnTokens {
		return errors.New("session billed tokens out of range")
	}
	s.billedIn, s.billedOut = in, out
	return nil
}

// startDay is the day of an RFC 3339 start time, or "" when it is not one,
// so the CSV header holds no text from the session.
func startDay(ts string) string {
	t, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		return ""
	}
	return t.UTC().Format(time.DateOnly)
}

// textOf is a turn's text: content is a string or a list of parts, whose
// text parts are joined as the CLI joins them.
func textOf(content json.RawMessage) (string, error) {
	if len(content) == 0 || string(content) == "null" {
		return "", nil
	}
	var str string
	if json.Unmarshal(content, &str) == nil {
		return str, nil
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &parts); err != nil {
		return "", errors.New("turn content is neither text nor parts")
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
	}
	return b.String(), nil
}

// modelName keeps a model name of lower-case letters, digits, dots and
// dashes, at most 64 bytes, else "unknown", so the CSV holds no text from
// the session.
func modelName(name string) string {
	if name == "" || len(name) > 64 {
		return "unknown"
	}
	for _, c := range name {
		if !nameByte(c) {
			return "unknown"
		}
	}
	return name
}

// nameByte reports whether c may appear in a model name the CSV keeps.
func nameByte(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '.' || c == '-'
}
