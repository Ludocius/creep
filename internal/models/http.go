package models

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Ludocius/creep/internal/gateway"
)

const (
	// MaxRetries caps Options.Retries: each retry is a full, budgeted call.
	MaxRetries = 5
	// maxOutputTokens caps Options.MaxOutputTokens, which is also reserved
	// from the budget on every call.
	maxOutputTokens = 1 << 20
	// maxPayloadBytes caps one request body, so a reservation (payload bytes
	// plus output cap) always fits the gateway's 2^31-1 budget limits.
	maxPayloadBytes = 8 << 20
	// maxLabelBytes matches the gateway's limit on logged labels.
	maxLabelBytes = 256
)

// Structured is how a request constrains the model to the output schema.
type Structured string

const (
	StructuredSchema  Structured = "json_schema" // response_format json_schema (OpenAI-compatible)
	StructuredGrammar Structured = "gbnf"        // llama.cpp grammar (OpenAI-compatible)
	StructuredTools   Structured = "tools"       // a forced call to the "output" tool
	StructuredPrompt  Structured = "prompt"      // no constraint; the prompt asks for JSON
)

var (
	// ErrOptions means NewHTTP got an unusable option. Messages never quote
	// the endpoint, which may carry credentials.
	ErrOptions = errors.New("invalid model options")
	// ErrRequest means Complete got an unusable Request.
	ErrRequest = errors.New("invalid model request")
)

// SendFunc sends one call. In production it is Through(log, client); tests
// replay recorded replies.
type SendFunc func(ctx context.Context, call gateway.Call) (*gateway.Reply, error)

// Through sends every call with log.Send, so consent, budget, egress.log and
// the allowlisted client apply.
func Through(log *gateway.EgressLog, client *gateway.Client) SendFunc {
	return func(ctx context.Context, call gateway.Call) (*gateway.Reply, error) {
		return log.Send(ctx, client, call)
	}
}

// Options configures NewHTTP. Contract, Endpoint and Model come from the
// resolved config (model.contract, model.endpoint, model.name).
type Options struct {
	Contract string // "openai", "anthropic" or "command"
	// Endpoint is the API base URL as the providers' SDKs take it:
	// "https://api.openai.com/v1" or "http://localhost:11434/v1" for
	// OpenAI-compatible APIs (/chat/completions is appended),
	// "https://api.anthropic.com" for Anthropic (/v1/messages is appended).
	// It may not carry userinfo, a query or a fragment. For "command" it is
	// gateway.Command.Endpoint and Send is ThroughCommand.
	Endpoint        string
	Model           string
	Key             Key        // KeyFromEnv; zero sends no credentials
	Structured      Structured // what the endpoint supports
	MaxOutputTokens int        // request's max_tokens and per-call reservation; 1 to 2^20
	Retries         int        // retries after an invalid reply; 0 to MaxRetries
	// Envelope is how a command CLI wraps its reply on stdout
	// (EnvelopeText, EnvelopeClaudeJSON, EnvelopeGeminiJSON or
	// EnvelopeAntigravityJSON); only the
	// command contract takes one.
	Envelope string
	Send     SendFunc
	// Rejected, when set, is told why each invalid reply was rejected,
	// retried or not. It gets the reason only, never the reply.
	Rejected func(why Rejection, cached bool)
}

// HTTP is a configured client for one model endpoint. It is safe for
// concurrent use; the gateway bounds concurrency per endpoint.
type HTTP struct {
	contract   string
	wire       wire
	url        string
	model      string
	key        Key
	structured Structured
	maxOutput  int
	retries    int
	send       SendFunc
	rejected   func(why Rejection, cached bool)
	failures   FailureRetry
}

// Readable reports whether body is a reply in the contract's envelope, so
// Complete would not fail it as ErrMalformedReply. A cache keeps and serves
// only such replies: an error page or a CLI's own error is no answer, and
// serving it again would repeat the failure for good (#825).
func (o Options) Readable(body []byte) bool {
	return o.parse(body) == nil
}

// CommandReported reports whether body is a CLI's own error, which it gave
// with exit 0 (ErrCommandReported).
func (o Options) CommandReported(body []byte) bool {
	return errors.Is(o.parse(body), ErrCommandReported)
}

func (o Options) parse(body []byte) error {
	w, err := wireFor(o.Contract, o.Structured, o.Envelope)
	if err != nil {
		return err
	}
	_, err = w.parse(body, o.Structured)
	return err
}

// usageReader is what each call's gateway.Call.Usage gets: the wire's
// parser, or nil for a command CLI with no envelope, which the gateway
// then charges and estimate prices at the #488 bound.
func (h *HTTP) usageReader() func([]byte) (gateway.Usage, bool) {
	if w, ok := h.wire.(commandWire); ok && !w.reportsUsage() {
		return nil
	}
	return h.wire.usage
}

// NewHTTP validates opts and returns a client for them.
func NewHTTP(opts Options) (*HTTP, error) {
	w, err := wireFor(opts.Contract, opts.Structured, opts.Envelope)
	if err != nil {
		return nil, err
	}
	url, err := modelURL(opts, w.path())
	if err != nil {
		return nil, err
	}
	if err := checkLimits(opts); err != nil {
		return nil, err
	}
	return &HTTP{
		contract: opts.Contract, wire: w, url: url, model: opts.Model, key: opts.Key,
		structured: opts.Structured, maxOutput: opts.MaxOutputTokens,
		retries: opts.Retries, send: opts.Send, rejected: opts.Rejected,
	}, nil
}

// Identity names the model a client talks to. Callers key per-model state
// (the calibration cache) on it; it never holds the API key.
type Identity struct {
	Contract string `json:"contract"`
	URL      string `json:"url"` // endpoint URL with the contract's path
	Model    string `json:"model"`
}

// Identity returns the contract, endpoint URL and model name of h.
func (h *HTTP) Identity() Identity {
	return Identity{Contract: h.contract, URL: h.url, Model: h.model}
}

// Settings are the client options that change what the same model
// answers: how output is constrained, how long a reply may be and how many
// invalid replies are retried. Callers that cache a measurement of the
// model (the calibration cache) key on them next to Identity.
type Settings struct {
	Structured      Structured `json:"structured"`
	MaxOutputTokens int        `json:"max_output_tokens"`
	Retries         int        `json:"retries"`
}

// Settings returns the result-affecting options of h.
func (h *HTTP) Settings() Settings {
	return Settings{Structured: h.structured, MaxOutputTokens: h.maxOutput, Retries: h.retries}
}

func wireFor(contract string, s Structured, envelope string) (wire, error) {
	if !validEnvelope(envelope) || (envelope != EnvelopeText && contract != "command") {
		return nil, fmt.Errorf("%w: envelope must be empty, %s, %s or %s, and only with contract command", ErrOptions, EnvelopeClaudeJSON, EnvelopeGeminiJSON, EnvelopeAntigravityJSON)
	}
	var w wire
	switch contract {
	case "openai":
		w = openAI{}
	case "anthropic":
		w = anthropic{}
	case "command":
		w = commandWire{envelope: envelope}
	default:
		return nil, fmt.Errorf("%w: contract must be openai, anthropic or command", ErrOptions)
	}
	if !w.supports(s) {
		return nil, fmt.Errorf("%w: contract %s does not support structured output %q", ErrOptions, contract, s)
	}
	return w, nil
}

// modelURL is the URL calls are sent to. For the command contract it is
// the gateway.Command's endpoint, which takes no API key: a CLI gets its
// credentials only through declared env names.
func modelURL(opts Options, path string) (string, error) {
	if opts.Contract != "command" {
		return endpointURL(opts.Endpoint, path)
	}
	if !strings.HasPrefix(opts.Endpoint, "command://") || hasControlOrSpace(opts.Endpoint) {
		return "", fmt.Errorf("%w: command contract needs the gateway command's endpoint", ErrOptions)
	}
	if !opts.Key.IsZero() {
		return "", fmt.Errorf("%w: command contract takes no API key; pass one to the CLI with model.env", ErrOptions)
	}
	return opts.Endpoint, nil
}

// endpointURL appends path to an http(s) base URL. The gateway parses and
// allowlists the result; here we only refuse what could carry credentials
// into the URL (userinfo, query) or change its meaning (fragment, spaces).
func endpointURL(base, path string) (string, error) {
	scheme := strings.HasPrefix(base, "https://") || strings.HasPrefix(base, "http://")
	if !scheme || strings.ContainsAny(base, "?#@\\") || hasControlOrSpace(base) {
		return "", fmt.Errorf("%w: endpoint must be an http(s) URL without userinfo, query or fragment", ErrOptions)
	}
	return strings.TrimRight(base, "/") + path, nil
}

func hasControlOrSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] <= ' ' || s[i] == 0x7f {
			return true
		}
	}
	return false
}

func checkLimits(opts Options) error {
	switch {
	case !validLabel(opts.Model):
		return fmt.Errorf("%w: model name must be 1-%d bytes", ErrOptions, maxLabelBytes)
	case opts.MaxOutputTokens < 1 || opts.MaxOutputTokens > maxOutputTokens:
		return fmt.Errorf("%w: max output tokens must be 1-%d", ErrOptions, maxOutputTokens)
	case opts.Retries < 0 || opts.Retries > MaxRetries:
		return fmt.Errorf("%w: retries must be 0-%d", ErrOptions, MaxRetries)
	case opts.Send == nil:
		return fmt.Errorf("%w: no SendFunc", ErrOptions)
	}
	return nil
}

func validLabel(s string) bool {
	return s != "" && len(s) <= maxLabelBytes
}
