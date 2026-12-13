package main

import (
	"encoding/json"
	"errors"
	"fmt"
)

// maxTurnTokens bounds every token count of a turn and a session's sums,
// so a planted record cannot overflow even a 32-bit int (three counts of
// at most 2^28 add to less than 2^31) or pass as a real bill.
const maxTurnTokens = 1 << 28

// sample is one call: the bytes creep sent and received and the tokens
// the provider billed.
type sample struct {
	model               string
	sent, received      int
	billedIn, billedOut int
}

// record is the part of a Gemini CLI session file the tool reads.
type record struct {
	Messages []message `json:"messages"`
}

type message struct {
	Type    string          `json:"type"`
	Content json.RawMessage `json:"content"`
	Model   string          `json:"model"`
	Tokens  *tokens         `json:"tokens"`
}

// tokens is the CLI's summary of a turn's usage metadata: input is
// promptTokenCount, which includes cached; output excludes thoughts.
type tokens struct {
	Input    int `json:"input"`
	Output   int `json:"output"`
	Cached   int `json:"cached"`
	Thoughts int `json:"thoughts"`
	Tool     int `json:"tool"`
}

// parseSession sums one session: the first user turn is what creep sent,
// the model turns' text is what the CLI printed, and every model turn's
// tokens are billed, since a call the CLI answers in several internal turns
// is billed for each. ok is false for a session with no user turn or no
// billed model turn, such as one that failed before the model answered.
func parseSession(data []byte) (s sample, ok bool, err error) {
	var r record
	if err := json.Unmarshal(data, &r); err != nil {
		return sample{}, false, errors.New("not a Gemini CLI session record")
	}
	sent, billed := false, false
	for _, m := range r.Messages {
		n, err := textBytes(m.Content)
		if err != nil {
			return sample{}, false, err
		}
		switch m.Type {
		case "user":
			if !sent {
				s.sent, sent = n, true
			}
		case "gemini":
			if err := s.bill(m.Tokens); err != nil {
				return sample{}, false, err
			}
			s.received += n
			billed = billed || m.Tokens != nil
			if s.model == "" {
				s.model = modelName(m.Model)
			}
		}
	}
	return s, sent && billed, nil
}

// bill adds one model turn's tokens; a count below zero or past
// maxTurnTokens is an error, not a sample.
func (s *sample) bill(t *tokens) error {
	if t == nil {
		return nil
	}
	for _, v := range []int{t.Input, t.Output, t.Cached, t.Thoughts, t.Tool} {
		if v < 0 || v > maxTurnTokens {
			return fmt.Errorf("token count %d out of range", v)
		}
	}
	in, out := s.billedIn+t.Input+t.Tool, s.billedOut+t.Output+t.Thoughts
	if in > maxTurnTokens || out > maxTurnTokens {
		return errors.New("session billed tokens out of range")
	}
	s.billedIn, s.billedOut = in, out
	return nil
}

// textBytes counts the bytes of a turn's text: content is a string or a
// list of parts, of which only text parts count.
func textBytes(content json.RawMessage) (int, error) {
	if len(content) == 0 || string(content) == "null" {
		return 0, nil
	}
	var str string
	if json.Unmarshal(content, &str) == nil {
		return len(str), nil
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &parts); err != nil {
		return 0, errors.New("turn content is neither text nor parts")
	}
	n := 0
	for _, p := range parts {
		n += len(p.Text)
	}
	return n, nil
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
