package gatewaytest

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/Ludocius/creep/internal/presets"
)

// Provenance is the header committed next to a replay fixture (#356): who
// answered, at which tier and when. Synthesized fixtures say so; a live
// one names the pinned model, its digest, the recording date and run, and
// Outcomes, what the recorded replies replay to, so a later replay is
// checked against what the model said rather than against the right answer.
type Provenance struct {
	Synthesized bool   `json:"synthesized"`
	Model       string `json:"model"`
	BaseModel   string `json:"base_model,omitempty"`
	BaseDigest  string `json:"base_digest,omitempty"`
	// Contract is "command" for a recording of a model CLI's stdout; empty
	// is the OpenAI-compatible contract.
	Contract string `json:"contract,omitempty"`
	// Envelope is the preset output a command recording's replies are in
	// (claude-json, gemini-json), reduced to what its parser reads; empty
	// is the CLI's bare text (#644). A replay reads them through it.
	Envelope string `json:"envelope,omitempty"`
	// Client names how a cloud model was reached when it has no digest to
	// pin: the preset and the CLI version (#385).
	Client   string            `json:"client,omitempty"`
	Tier     string            `json:"tier"`
	Recorded string            `json:"recorded"`
	Run      string            `json:"run,omitempty"`
	Note     string            `json:"note"`
	Outcomes map[string]string `json:"outcomes,omitempty"`
}

// Environment of a live-record run, read into a live Provenance.
const (
	LiveBaseModelEnv  = "CREEP_LIVE_BASE_MODEL"
	LiveBaseDigestEnv = "CREEP_LIVE_BASE_DIGEST"
	LiveRunEnv        = "CREEP_LIVE_RUN"
	LiveClientEnv     = "CREEP_LIVE_CLIENT"
)

// ContractCommand is Provenance.Contract for a command model.
const ContractCommand = "command"

var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// clientPattern is a CREEP_LIVE_CLIENT header text, such as "claude-code
// preset, Claude Code 2.1.327": letters, digits, spaces and plain
// punctuation, no path separator, "@" or ":" (so no path, email or URL).
var clientPattern = regexp.MustCompile(`^[A-Za-z0-9 ._,()+-]{1,128}$`)

// LiveProvenance is the header of a fixture recorded now from s at tier.
func LiveProvenance(s LiveSettings, tier, note string, outcomes map[string]string) Provenance {
	p := Provenance{
		Model: s.Model, BaseModel: os.Getenv(LiveBaseModelEnv), BaseDigest: os.Getenv(LiveBaseDigestEnv),
		Client: os.Getenv(LiveClientEnv),
		Tier:   tier, Recorded: time.Now().UTC().Format(time.DateOnly), Run: os.Getenv(LiveRunEnv),
		Note: note, Outcomes: outcomes,
	}
	if s.Run != "" {
		p.Contract, p.Envelope = ContractCommand, s.Envelope
	}
	return p
}

// SynthesizedProvenance is the header of a fixture synthesized now.
func SynthesizedProvenance(model, tier, note string) Provenance {
	return Provenance{Synthesized: true, Model: model, Tier: tier, Recorded: time.Now().UTC().Format(time.DateOnly), Note: note}
}

// ReadProvenance reads and checks the header at path.
func ReadProvenance(path string) (Provenance, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Provenance{}, fmt.Errorf("provenance: %w", err)
	}
	var p Provenance
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Provenance{}, fmt.Errorf("provenance %s: %w", path, err)
	}
	return p, p.check()
}

func (p Provenance) check() error {
	switch {
	case p.Model == "" || p.Tier == "" || p.Note == "":
		return errors.New("provenance: model, tier and note must be set")
	case !datePattern.MatchString(p.Recorded):
		return errors.New("provenance: recorded must be a YYYY-MM-DD date")
	case p.Contract != "" && p.Contract != ContractCommand:
		return fmt.Errorf("provenance: contract %q: want %q or none", p.Contract, ContractCommand)
	case !validEnvelope(p.Envelope) || (p.Envelope != "" && p.Contract != ContractCommand):
		return fmt.Errorf("provenance: envelope %q: want %s, %s or %s, and only with contract %q", p.Envelope, presets.OutputClaudeJSON, presets.OutputGeminiJSON, presets.OutputAntigravityJSON, ContractCommand)
	case p.Synthesized:
		return nil
	case p.BaseModel == "" || len(p.Outcomes) == 0:
		return errors.New("provenance: a live fixture names its base model and outcomes")
	case p.Contract == ContractCommand && p.Client == "":
		return errors.New("provenance: a live command fixture names its client (preset and CLI version)")
	case !clientPattern.MatchString(p.Client) && p.Client != "":
		return errors.New("provenance: client must be at most 128 printable characters with no path, email or URL")
	case p.Contract == "" && p.BaseDigest == "":
		return errors.New("provenance: a live HTTP fixture names its base model's digest")
	}
	return nil
}

// WriteProvenance writes p to path, indented, with a trailing newline.
func WriteProvenance(path string, p Provenance) error {
	if err := p.check(); err != nil {
		return err
	}
	out, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o600)
}

// Fields a committed reply must not carry: provider response metadata
// that identifies a request, a route or an account (#356).
var forbiddenFields = []string{
	"system_fingerprint", "created", "provider", "x-request-id", "request_id",
	"service_tier", "route", "routing", "authorization", "api_key", "x-api-key",
}

// allowedIDs are the placeholder response IDs fixtures use; a provider's
// own ID (chatcmpl-213, msg_01…) is refused.
var allowedIDs = map[string]bool{NormalizedID: true, "chatcmpl-fake": true}

var (
	urlPattern = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^\s"\\/]+`)
	keyPattern = regexp.MustCompile(`\b(sk-[A-Za-z0-9_-]{8,}|sk_(live|test)_[A-Za-z0-9]{8,}|Bearer\s+[A-Za-z0-9._-]{8,}|` +
		`AIza[0-9A-Za-z_-]{20,}|ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|(AKIA|ASIA)[0-9A-Z]{16})`)
	// hostPortPattern finds an endpoint written without a scheme: an IPv4
	// address, localhost or a dotted name, then a port.
	hostPortPattern = regexp.MustCompile(`(?i)\b(localhost|\d{1,3}(\.\d{1,3}){3}|[a-z0-9-]+(\.[a-z0-9-]+)+):\d{2,5}\b`)
	// sourceFile is the one dotted name:number a reply may hold: a file and
	// a line, such as app.py:44.
	sourceFile = regexp.MustCompile(`(?i)\.(py|js|mjs|ts|go|rb|php|java|kt|cs|rs|c|h|cpp|sh|txt|json|ya?ml|html?)$`)
)

// CheckReplyHygiene returns an error when a recorded reply body holds an
// endpoint (a URL whose host is not under .invalid, or a bare host:port),
// something shaped like a key, a provider response ID or a routing field.
func CheckReplyHygiene(body []byte) error {
	if err := checkEndpoints(string(body)); err != nil {
		return err
	}
	if k := keyPattern.FindString(string(body)); k != "" {
		return errors.New("reply holds something shaped like a key")
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return fmt.Errorf("reply does not parse: %w", err)
	}
	for _, f := range forbiddenFields {
		if _, ok := top[f]; ok {
			return fmt.Errorf("reply holds the field %q", f)
		}
	}
	return checkID(top["id"])
}

// emailPattern finds an email address, which names a person or an account.
var emailPattern = regexp.MustCompile(`(?i)\b[a-z0-9._%+-]+@([a-z0-9-]+(\.[a-z0-9-]+)+)\b`)

// reservedDomain is a domain no one can own (RFC 2606, RFC 6761): an
// address there names no account.
func reservedDomain(host string) bool {
	host = strings.ToLower(host)
	for _, d := range []string{"invalid", "example", "test", "example.com", "example.net", "example.org"} {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// checkEmails refuses an email address outside a reserved domain.
func checkEmails(body string) error {
	for _, m := range emailPattern.FindAllStringSubmatch(body, -1) {
		if !reservedDomain(m[1]) {
			return fmt.Errorf("reply holds an email address: %q", m[0])
		}
	}
	return nil
}

// checkEndpoints refuses every URL outside .invalid, every host:port that
// is not a source file and line or under .invalid, and every email address
// outside a reserved domain.
func checkEndpoints(body string) error {
	if err := checkEmails(body); err != nil {
		return err
	}
	for _, u := range urlPattern.FindAllString(body, -1) {
		host := u[strings.Index(u, "://")+3:]
		if !strings.HasSuffix(strings.ToLower(host), ".invalid") {
			return fmt.Errorf("reply holds an endpoint: %q", u)
		}
	}
	for _, m := range hostPortPattern.FindAllStringSubmatch(body, -1) {
		if !sourceFile.MatchString(m[1]) && !strings.HasSuffix(strings.ToLower(m[1]), ".invalid") {
			return fmt.Errorf("reply holds an endpoint: %q", m[0])
		}
	}
	return nil
}

func checkID(raw json.RawMessage) error {
	if raw == nil {
		return nil
	}
	var id string
	if err := json.Unmarshal(raw, &id); err != nil || !allowedIDs[id] {
		return fmt.Errorf("reply holds a provider response id %s", raw)
	}
	return nil
}

// CheckStoreRecording checks the reply held by one internal/state cache
// recording file (a JSON line whose response is base64).
func CheckStoreRecording(path string) error {
	return checkRecording(path, CheckReplyHygiene)
}

// CheckCommandStoreRecording is CheckStoreRecording for a recording of a
// command model's stdout through envelope (CheckEnvelopeReplyHygiene).
func CheckCommandStoreRecording(path, envelope string) error {
	return checkRecording(path, func(body []byte) error { return CheckEnvelopeReplyHygiene(envelope, body) })
}

func checkRecording(path string, check func([]byte) error) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var rec struct {
		Response string `json:"response"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return fmt.Errorf("recording %s: %w", path, err)
	}
	body, err := base64.StdEncoding.DecodeString(rec.Response)
	if err != nil {
		return fmt.Errorf("recording %s: %w", path, err)
	}
	return check(body)
}
