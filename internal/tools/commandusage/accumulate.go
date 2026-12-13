package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// maxLineBytes bounds one JSONL record; a longer line is an error, so a
// planted file cannot make the scanner grow without limit.
const maxLineBytes = 8 << 20

// line is any record of a session file: a message ({"id",...}), a rewind
// ({"$rewindTo"}), a patch ({"$patch"}), a metadata update ({"$set"}) or
// the metadata line ({"sessionId","projectHash",...}), told apart as the
// Gemini CLI 0.70.0 does (createJsonlRecordAccumulator).
type line struct {
	ID          *string         `json:"id"`
	RewindTo    *string         `json:"$rewindTo"`
	Patch       *patch          `json:"$patch"`
	Set         *metadata       `json:"$set"`
	SessionID   *string         `json:"sessionId"`
	ProjectHash *string         `json:"projectHash"`
	StartTime   string          `json:"startTime"`
	Messages    []message       `json:"messages"`
	Type        string          `json:"type"`
	Content     json.RawMessage `json:"content"`
	Model       string          `json:"model"`
	Tokens      *tokens         `json:"tokens"`
}

type metadata struct {
	StartTime *string   `json:"startTime"`
	Messages  []message `json:"messages"`
}

// patch changes recorded messages: a new content for one id or several,
// and ids to remove. orderIds is not applied: it reorders turns without
// changing what any of them sent, printed or billed.
type patch struct {
	ID        *string         `json:"id"`
	Content   json.RawMessage `json:"content"`
	Updates   []contentUpdate `json:"updates"`
	RemoveIDs []string        `json:"removeIds"`
}

type contentUpdate struct {
	ID      *string         `json:"id"`
	Content json.RawMessage `json:"content"`
}

type message struct {
	ID      *string         `json:"id"`
	Type    string          `json:"type"`
	Content json.RawMessage `json:"content"`
	Model   string          `json:"model"`
	Tokens  *tokens         `json:"tokens"`
}

// conversation is the session's messages in recorded order, the last
// record per id kept in the place the id was first recorded, as the CLI's
// Map does. order may hold stale entries; pos says which one is live.
type conversation struct {
	sessionID, startTime string
	order                []string
	pos                  map[string]int
	byID                 map[string]message
}

func newConversation() *conversation {
	return &conversation{pos: map[string]int{}, byID: map[string]message{}}
}

// readConversation replays a session file: a legacy .json file, one
// metadata record holding every message (however it is laid out), or
// JSONL, one record per line. A JSONL line that is not JSON is skipped, as
// the CLI skips it (a run cut off mid write leaves one); a JSON line that
// does not decode, and a file with no record at all, are errors.
func readConversation(data []byte) (*conversation, error) {
	c := newConversation()
	if json.Valid(data) { // a legacy file, or a JSONL file of one record
		var l line
		if json.Unmarshal(data, &l) != nil {
			return nil, errors.New("not a Gemini CLI session record")
		}
		c.apply(l)
		return c, nil
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64<<10), maxLineBytes)
	records := 0
	for sc.Scan() {
		raw := bytes.TrimSpace(sc.Bytes())
		if len(raw) == 0 {
			continue
		}
		if !json.Valid(raw) {
			continue // a torn line, as a run cut off mid write leaves
		}
		var l line
		if err := json.Unmarshal(raw, &l); err != nil {
			// Valid JSON of the wrong shape ("input":"9000", 1.5, 1e30)
			// is a changed layout; skipping it would drop its bill.
			return nil, errors.New("a session record has fields of the wrong type")
		}
		records++
		c.apply(l)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("record past %d bytes or unreadable: %w", maxLineBytes, err)
	}
	if records == 0 {
		return nil, errors.New("not a Gemini CLI session record")
	}
	return c, nil
}

// apply replays one record in the CLI's order of checks.
func (c *conversation) apply(l line) {
	switch {
	case l.RewindTo != nil:
		c.rewind(*l.RewindTo)
	case l.Patch != nil:
		c.patch(*l.Patch)
	case l.ID != nil:
		c.put(message{ID: l.ID, Type: l.Type, Content: l.Content, Model: l.Model, Tokens: l.Tokens})
	case l.Set != nil:
		if l.Set.StartTime != nil {
			c.startTime = *l.Set.StartTime
		}
		if l.Set.Messages != nil {
			c.reset()
			c.putAll(l.Set.Messages)
		}
	case l.SessionID != nil && l.ProjectHash != nil:
		c.sessionID = *l.SessionID
		if l.StartTime != "" {
			c.startTime = l.StartTime
		}
		c.putAll(l.Messages)
	}
}

func (c *conversation) putAll(ms []message) {
	for _, m := range ms {
		if m.ID != nil {
			c.put(m)
		}
	}
}

// put records m, replacing an earlier record with its id in place.
func (c *conversation) put(m message) {
	id := *m.ID
	if _, live := c.byID[id]; !live {
		c.pos[id] = len(c.order)
		c.order = append(c.order, id)
	}
	c.byID[id] = m
}

func (c *conversation) remove(id string) {
	delete(c.byID, id)
	delete(c.pos, id)
}

func (c *conversation) reset() {
	c.order, c.pos, c.byID = nil, map[string]int{}, map[string]message{}
}

// rewind drops the message id and every later one; an unknown id drops
// them all, as the CLI does.
func (c *conversation) rewind(id string) {
	at, live := c.pos[id]
	if !live {
		c.reset()
		return
	}
	for _, later := range c.order[at:] {
		if c.pos[later] >= at {
			c.remove(later)
		}
	}
	c.order = c.order[:at]
}

func (c *conversation) patch(p patch) {
	if p.ID != nil {
		c.setContent(*p.ID, p.Content)
	}
	for _, u := range p.Updates {
		if u.ID != nil {
			c.setContent(*u.ID, u.Content)
		}
	}
	for _, id := range p.RemoveIDs {
		c.remove(id)
	}
}

func (c *conversation) setContent(id string, content json.RawMessage) {
	m, live := c.byID[id]
	if !live || content == nil {
		return
	}
	m.Content = content
	c.byID[id] = m
}

// messages is the live messages in order.
func (c *conversation) messages() []message {
	var out []message
	for i, id := range c.order {
		if p, live := c.pos[id]; live && p == i {
			out = append(out, c.byID[id])
		}
	}
	return out
}
