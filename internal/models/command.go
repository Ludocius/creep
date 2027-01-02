package models

import (
	"bytes"
	"context"
	"strings"

	"github.com/Ludocius/creep/internal/gateway"
)

// commandWire is the command contract: the prompt as plain text on stdin,
// the model's JSON object on stdout, alone or inside the CLI's envelope
// (EnvelopeClaudeJSON, EnvelopeGeminiJSON, #561;
// EnvelopeAntigravityJSON, #337). A CLI has no
// structured-output switch creep can rely on, so the schema travels in the
// prompt and the model's text gets the same strict decoding as an HTTP
// reply, whichever envelope carried it.
type commandWire struct {
	envelope string
}

// ThroughCommand runs every call with log.Exec, so consent, the budget,
// egress.log and the process limits apply as they do for HTTP.
func ThroughCommand(log *gateway.EgressLog, cmd *gateway.Command) SendFunc {
	return func(ctx context.Context, call gateway.Call) (*gateway.Reply, error) {
		return log.Exec(ctx, cmd, call)
	}
}

func (commandWire) path() string { return "" }

func (commandWire) supports(s Structured) bool { return s == StructuredPrompt }

// headers is empty: a CLI gets credentials only from env names the user
// declared (model.env), never from creep.
func (commandWire) headers(Key) map[string][]string { return nil }

func (commandWire) body(_ *HTTP, req Request, prompt string) ([]byte, error) {
	var b strings.Builder
	if req.System != "" {
		b.WriteString(req.System)
		b.WriteString("\n\n")
	}
	b.WriteString(prompt)
	if len(req.Schema) > 0 {
		b.WriteString("\n\nReply with only one JSON object, no prose and no code fence, that matches this JSON schema:\n")
		b.Write(bytes.TrimSpace(req.Schema))
	}
	return []byte(b.String()), nil
}

// parse returns the model's text: stdout itself with no envelope, else
// the text field of the CLI's envelope. An empty text is an invalid reply
// (retried); an envelope of another shape, or one that reports an error,
// is a malformed reply.
func (w commandWire) parse(body []byte, _ Structured) (reply, error) {
	switch w.envelope {
	case EnvelopeClaudeJSON:
		return parseClaude(body)
	case EnvelopeGeminiJSON:
		return parseGemini(body)
	case EnvelopeAntigravityJSON:
		return parseAntigravity(body)
	}
	return textReply(body), nil
}

// usage is the bill the CLI's envelope reports. With no envelope a CLI
// reports none, so EgressLog.Exec charges a bound from the bytes sent and
// received plus the CLI's unseen overhead (#483, #488), and reads none
// that the gateway would also check (plausibleCommandUsage).
func (w commandWire) usage(body []byte) (gateway.Usage, bool) {
	switch w.envelope {
	case EnvelopeClaudeJSON:
		return claudeUsage(body)
	case EnvelopeGeminiJSON:
		return geminiUsage(body)
	case EnvelopeAntigravityJSON:
		return antigravityUsage(body)
	}
	return gateway.Usage{}, false
}

// reportsUsage says whether calls carry a usage reader: only an envelope
// has a bill, and a nil Call.Usage is what prices a command call at the
// #488 bound (gateway.CallPricing).
func (w commandWire) reportsUsage() bool { return w.envelope != EnvelopeText }
