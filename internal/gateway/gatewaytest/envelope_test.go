package gatewaytest

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/presets"
)

// Synthetic stdout of each CLI's JSON output, shaped as the #561 replay
// fixtures in internal/models/testdata/replay, with the session fields a
// real run carries (ids zeroed, no real content).
var (
	claudeStdout = `{"type":"result","subtype":"success","is_error":false,"duration_ms":2763,"duration_api_ms":2610,` +
		`"num_turns":1,"result":` + strconv.Quote(fakeAnswer) + `,"stop_reason":"end_turn",` +
		`"session_id":"00000000-0000-4000-8000-000000000000","total_cost_usd":0.0213,` +
		`"usage":{"input_tokens":3,"cache_creation_input_tokens":1404,"cache_read_input_tokens":5050,"output_tokens":45,` +
		`"server_tool_use":{"web_search_requests":0},"service_tier":"standard"},` +
		`"modelUsage":{"claude-sonnet-5-5":{"inputTokens":3,"outputTokens":45,"cacheReadInputTokens":5050,` +
		`"cacheCreationInputTokens":1404,"costUSD":0.0213,"contextWindow":200000}},` +
		`"permission_denials":[],"uuid":"00000000-0000-4000-8000-000000000001"}` + "\n"
	geminiStdout = `{"session_id":"00000000-0000-4000-8000-000000000000","response":` + strconv.Quote(fakeAnswer) + `,` +
		`"stats":{"models":{"gemini-2.5-pro":{"api":{"totalRequests":1,"totalErrors":0,"totalLatencyMs":3120},` +
		`"tokens":{"input":2210,"prompt":6890,"candidates":52,"total":7131,"cached":4680,"thoughts":189,"tool":0}}},` +
		`"tools":{"totalCalls":0},"files":{"totalLinesAdded":0}}}` + "\n"
	agyStdout = `{"conversation_id":"00000000-0000-4000-8000-000000000000","status":"SUCCESS","response":` + strconv.Quote(fakeAnswer) + `,` +
		`"duration_seconds":2.45,"num_turns":1,"usage":{"input_tokens":2028,"output_tokens":367,"thinking_tokens":310,` +
		`"cache_read_tokens":1024,"total_tokens":2395}}` + "\n"
)

// What models.RecordedEnvelope stores of each stdout above: the fields
// its parser reads, keys sorted.
var (
	claudeReduced = `{"is_error":false,"modelUsage":{"claude-sonnet-5-5":{"cacheCreationInputTokens":1404,` +
		`"cacheReadInputTokens":5050,"inputTokens":3,"outputTokens":45}},"result":` + strconv.Quote(fakeAnswer) +
		`,"subtype":"success","type":"result","usage":{"cache_creation_input_tokens":1404,"cache_read_input_tokens":5050,` +
		`"input_tokens":3,"output_tokens":45}}`
	geminiReduced = `{"response":` + strconv.Quote(fakeAnswer) + `,"stats":{"models":{"gemini-2.5-pro":{"tokens":` +
		`{"candidates":52,"prompt":6890,"thoughts":189,"tool":0,"total":7131}}}}}`
	agyReduced = `{"response":` + strconv.Quote(fakeAnswer) + `,"status":"SUCCESS","usage":` +
		`{"cache_read_tokens":1024,"input_tokens":2028,"output_tokens":367,"total_tokens":2395}}`
)

// envelopes pairs each preset output with its synthetic stdout and what a
// recording stores of it.
var envelopes = []struct{ name, stdout, reduced string }{
	{presets.OutputClaudeJSON, claudeStdout, claudeReduced},
	{presets.OutputGeminiJSON, geminiStdout, geminiReduced},
	{presets.OutputAntigravityJSON, agyStdout, agyReduced},
}

// fixedReducer stands in for models.RecordedEnvelope, which gatewaytest
// may not import: it returns out whatever stdout is.
func fixedReducer(out string, err error) Reducer {
	return func(string, []byte) ([]byte, error) { return []byte(out), err }
}

// identity is a broken reducer that keeps stdout whole.
func identity(_ string, stdout []byte) ([]byte, error) { return stdout, nil }

// A recording stores the reducer's envelope only when it passes the
// hygiene check, so a reducer that keeps a session field, or none at all,
// records nothing.
func TestRecordedCommandReply(t *testing.T) {
	errReduce := errors.New("not one object")
	for _, e := range envelopes {
		for _, tt := range []struct {
			name   string
			reduce Reducer
			ok     bool
		}{
			{"reduced", fixedReducer(e.reduced, nil), true},
			{"no reducer", nil, false},
			{"reducer keeps stdout", identity, false},
			{"reducer fails", fixedReducer("", errReduce), false},
		} {
			t.Run(e.name+" "+tt.name, func(t *testing.T) {
				r, err := RecordedCommandReply(e.name, tt.reduce, &gateway.Reply{Body: []byte(e.stdout)})
				if (err == nil) != tt.ok {
					t.Fatalf("err %v, want ok %v", err, tt.ok)
				}
				if tt.ok && string(r.Body) != e.reduced {
					t.Fatalf("stored %s", r.Body)
				}
			})
		}
	}
	r, err := RecordedCommandReply("", nil, &gateway.Reply{Body: []byte(fakeAnswer)})
	if err != nil || string(r.Body) != fakeAnswer {
		t.Fatalf("bare text: %s, %v", r.Body, err)
	}
}

// Acceptance (#644): the hygiene check refuses an envelope that still
// holds a session identifier or a field its parser does not read, in both
// envelopes and at any depth, and checks the model's text inside it.
func TestEnvelopeReplyHygiene(t *testing.T) {
	claude, gemini := claudeReduced, geminiReduced
	withText := func(body, text string) string {
		return strings.Replace(body, strconv.Quote(fakeAnswer), strconv.Quote(text), 1)
	}
	for _, tt := range []struct {
		name, envelope, body string
		ok                   bool
	}{
		{"claude reduced", presets.OutputClaudeJSON, claude, true},
		{"gemini reduced", presets.OutputGeminiJSON, gemini, true},
		{"claude raw", presets.OutputClaudeJSON, claudeStdout, false},
		{"antigravity reduced", presets.OutputAntigravityJSON, agyReduced, true},
		{"antigravity status as prose", presets.OutputAntigravityJSON, strings.Replace(agyReduced, `"SUCCESS"`, `"see /home/jane"`, 1), false},
		{"antigravity raw", presets.OutputAntigravityJSON, agyStdout, false},
		{"antigravity conversation_id", presets.OutputAntigravityJSON, `{"conversation_id":"c",` + agyReduced[1:], false},
		{"gemini raw", presets.OutputGeminiJSON, geminiStdout, false},
		{"claude session_id", presets.OutputClaudeJSON, `{"session_id":"s",` + claude[1:], false},
		{"claude uuid", presets.OutputClaudeJSON, `{"uuid":"u",` + claude[1:], false},
		{"claude total_cost_usd", presets.OutputClaudeJSON, `{"total_cost_usd":0.1,` + claude[1:], false},
		{"claude duration_ms", presets.OutputClaudeJSON, `{"duration_ms":1,` + claude[1:], false},
		{"claude nested costUSD", presets.OutputClaudeJSON, strings.Replace(claude, `"inputTokens":3`, `"costUSD":1,"inputTokens":3`, 1), false},
		{"claude unknown field", presets.OutputClaudeJSON, `{"stop_reason":"end_turn",` + claude[1:], false},
		{"gemini session_id", presets.OutputGeminiJSON, `{"session_id":"s",` + gemini[1:], false},
		{"gemini nested totalLatencyMs", presets.OutputGeminiJSON, strings.Replace(gemini, `"tokens":{`, `"api":{"totalLatencyMs":1},"tokens":{`, 1), false},
		{"gemini unknown field", presets.OutputGeminiJSON, `{"tools":{},` + gemini[1:], false},
		{"claude text with a session field", presets.OutputClaudeJSON, withText(claude, `{"verdict":"x","session_id":"s"}`), false},
		{"gemini text with a home path", presets.OutputGeminiJSON, withText(gemini, `{"note":"/home/someone/x"}`), false},
		{"gemini text with a provider id", presets.OutputGeminiJSON, withText(gemini, `{"id":"msg_01ABC"}`), false},
		{"envelope recorded as bare text", "", claudeStdout, false},
		{"envelope not an object", presets.OutputClaudeJSON, `"text"`, false},
		{"duplicate key", presets.OutputGeminiJSON, `{"response":"a","response":"b"}`, false},
		{"unknown envelope", "codex-json", claude, false},
		{"claude refused count kept null", presets.OutputClaudeJSON, strings.Replace(claude, `"output_tokens":45`, `"output_tokens":null`, 1), true},
		{"claude count as a string", presets.OutputClaudeJSON, strings.Replace(claude, `"output_tokens":45`, `"output_tokens":"45"`, 1), false},
		{"claude count with a fraction", presets.OutputClaudeJSON, strings.Replace(claude, `"output_tokens":45`, `"output_tokens":45.5`, 1), false},
		{"gemini negative count", presets.OutputGeminiJSON, strings.Replace(gemini, `"tool":0`, `"tool":-1`, 1), false},
		{"gemini count past 2^31-1", presets.OutputGeminiJSON, strings.Replace(gemini, `"tool":0`, `"tool":4294967296`, 1), false},
		{"claude type as free text", presets.OutputClaudeJSON, strings.Replace(claude, `"type":"result"`, `"type":"see session 0000"`, 1), false},
		{"claude subtype too long", presets.OutputClaudeJSON, strings.Replace(claude, `"subtype":"success"`, `"subtype":"`+strings.Repeat("s", 33)+`"`, 1), false},
		{"claude is_error as a string", presets.OutputClaudeJSON, strings.Replace(claude, `"is_error":false`, `"is_error":"false"`, 1), false},
		{"claude usage as a string", presets.OutputClaudeJSON, claude[:strings.Index(claude, `"usage":`)] + `"usage":"x"}`, false},
		{"claude usage as a sentence", presets.OutputClaudeJSON, claude[:strings.Index(claude, `"usage":`)] + `"usage":"session abc"}`, false},
		{"gemini error as a string", presets.OutputGeminiJSON, `{"error":"quota exceeded for project 1234",` + gemini[1:], false},
		{"claude model name with a path", presets.OutputClaudeJSON, strings.Replace(claude, `"claude-sonnet-5-5"`, `"opt/session/0000"`, 1), false},
		{"gemini model name with a space", presets.OutputGeminiJSON, strings.Replace(gemini, `"gemini-2.5-pro"`, `"gemini 2.5 pro"`, 1), false},
		{"gemini model name too long", presets.OutputGeminiJSON, strings.Replace(gemini, `"gemini-2.5-pro"`, `"`+strings.Repeat("g", 65)+`"`, 1), false},
		{"bare text", "", fakeAnswer, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := CheckEnvelopeReplyHygiene(tt.envelope, []byte(tt.body))
			if (err == nil) != tt.ok {
				t.Fatalf("err %v, want ok %v", err, tt.ok)
			}
		})
	}
}

// A live recording through a preset's envelope stores the reduced
// envelope; Exec, for the tool canary, still returns stdout byte for byte.
func TestLiveCommandRecordsTheReducedEnvelope(t *testing.T) {
	for _, e := range envelopes {
		t.Run(e.name, func(t *testing.T) {
			s, _ := fakeSettings(t, e.name)
			s.Envelope, s.Reduce = e.name, fixedReducer(e.reduced, nil)
			cli := LiveCommand(t, s)
			call := gateway.Call{Endpoint: cli.Command.Endpoint(), Model: "fake", Purpose: "reader", Payload: []byte("p"), ReserveTokens: 100}
			raw, err := cli.Exec(context.Background(), call)
			if err != nil || string(raw.Body) != e.stdout {
				t.Fatalf("exec = %q, %v", raw.Body, err)
			}
			r, err := cli.Send(context.Background(), call)
			if err != nil {
				t.Fatalf("send: %v", err)
			}
			if string(r.Body) != e.reduced {
				t.Fatalf("send stored %s", r.Body)
			}
		})
	}
	s, _ := fakeSettings(t, presets.OutputClaudeJSON)
	cli := LiveCommand(t, s)
	call := gateway.Call{Endpoint: cli.Command.Endpoint(), Model: "fake", Purpose: "reader", Payload: []byte("p"), ReserveTokens: 100}
	if _, err := cli.Send(context.Background(), call); err == nil {
		t.Fatal("an envelope recorded as bare text kept its session fields")
	}
}

func TestEnvelopeProvenance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "provenance.json")
	base := Provenance{
		Model: "m", BaseModel: "m", Contract: ContractCommand, Envelope: presets.OutputGeminiJSON,
		Client: "gemini preset, Gemini CLI 0.70.0", Tier: "M", Recorded: "2026-12-14", Note: "n",
		Outcomes: map[string]string{"a": "b"},
	}
	if err := WriteProvenance(path, base); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadProvenance(path); err != nil || got.Envelope != base.Envelope {
		t.Fatalf("read %+v, %v", got, err)
	}
	for _, tt := range []struct {
		name string
		edit func(*Provenance)
	}{
		{"unknown envelope", func(p *Provenance) { p.Envelope = "codex-json" }},
		{"envelope on HTTP", func(p *Provenance) { p.Contract, p.BaseDigest = "", "sha256:00" }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p := base
			tt.edit(&p)
			if err := WriteProvenance(path, p); err == nil {
				t.Fatal("accepted")
			}
		})
	}
}
