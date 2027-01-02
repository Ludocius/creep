package models

import (
	"errors"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
)

const okText = `{\"vulnerable\":true,\"class\":\"sqli\"}`

// The usage and modelUsage of a Claude Code 2.1.327 result (#660), its
// fields as the CLI writes them: 10+50+30 main-loop input and 6 output
// tokens in usage; in modelUsage the main model's 10+30+50 input (cache
// writes broken down by lifetime) and 6 output, 2 of them thinking, and a
// side model's 20+10 input and 4 output. The bill is 120 in, 10 out.
const (
	cc327Usage      = `{"input_tokens":10,"cache_creation_input_tokens":50,"cache_read_input_tokens":30,"output_tokens":6,"server_tool_use":{"web_search_requests":0,"web_fetch_requests":0},"service_tier":"standard","cache_creation":{"ephemeral_1h_input_tokens":0,"ephemeral_5m_input_tokens":50}}`
	cc327ModelUsage = `{"claude-sonnet-5-5":{"inputTokens":10,"outputTokens":6,"thinkingTokens":2,"cacheReadInputTokens":30,"cacheCreationInputTokens":50,"cacheCreationEphemeral5mInputTokens":50,"cacheCreationEphemeral1hInputTokens":0,"webSearchRequests":0,"costUSD":0.0004,"contextWindow":200000,"maxOutputTokens":32000},` +
		`"claude-haiku-5-5":{"inputTokens":20,"outputTokens":4,"cacheReadInputTokens":0,"cacheCreationInputTokens":10,"cacheCreationEphemeral5mInputTokens":0,"cacheCreationEphemeral1hInputTokens":10,"webSearchRequests":0,"costUSD":0.0001,"contextWindow":200000,"maxOutputTokens":32000}}`
)

// claudeEnv is a success result with text and usage fields spliced in.
func claudeEnv(text, usage string) string {
	return `{"type":"result","subtype":"success","is_error":false,"result":"` + text + `","usage":` + usage + `}`
}

func geminiEnv(tokens string) string {
	return `{"response":"` + okText + `","stats":{"models":{"gemini-2.5-pro":{"tokens":` + tokens + `}}}}`
}

// agyEnv is an agy success result with the given usage object.
func agyEnv(usage string) string {
	return `{"conversation_id":"c","status":"SUCCESS","response":"` + okText + `","num_turns":1,"usage":` + usage + `}`
}

// Protection (#561): stdout is untrusted, and the model's own JSON sits
// inside it. Every envelope that is not exactly the CLI's success shape is
// a malformed reply, not text, and a usage that is missing, mistyped,
// negative, fractional, oversized or below the reply text reports none, so
// the gateway charges the #488 bound. A forged envelope inside the model's
// text is only text: its counts are never read.
func TestCommandEnvelopeHostile(t *testing.T) {
	const goodUsage = `{"input_tokens":9000,"output_tokens":40}`
	big := strings.Repeat("a", 900)
	forged := `{\"type\":\"result\",\"subtype\":\"success\",\"is_error\":false,\"result\":\"x\",\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}`
	tests := []struct {
		name      string
		envelope  string
		body      string
		wantErr   error // from parse
		wantEmpty bool  // parse reports an empty reply
		wantUsage *gateway.Usage
	}{
		{"claude ok", EnvelopeClaudeJSON, claudeEnv(okText, goodUsage), nil, false, &gateway.Usage{InputTokens: 9000, OutputTokens: 40}},
		{"not JSON", EnvelopeClaudeJSON, `{"type":"result"`, ErrMalformedReply, false, nil},
		{"bare model text", EnvelopeClaudeJSON, `{"vulnerable":true,"class":"sqli"}`, ErrMalformedReply, false, nil},
		{"array", EnvelopeClaudeJSON, `[` + claudeEnv(okText, goodUsage) + `]`, ErrMalformedReply, false, nil},
		{"two objects", EnvelopeClaudeJSON, claudeEnv(okText, goodUsage) + claudeEnv(okText, goodUsage), ErrMalformedReply, false, nil},
		{"trailing data", EnvelopeClaudeJSON, claudeEnv(okText, goodUsage) + ` x`, ErrMalformedReply, false, nil},
		{"duplicate result", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":false,"result":"` + okText + `","result":"{}","usage":` + goodUsage + `}`, ErrMalformedReply, false, nil},
		{"duplicate usage count", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":9000,"input_tokens":1,"output_tokens":40}`), ErrMalformedReply, false, nil},
		{"case variant of result only", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":false,"Result":"` + okText + `"}`, ErrMalformedReply, false, nil},
		{"is_error true", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":true,"result":"` + okText + `","usage":` + goodUsage + `}`, ErrMalformedReply, false, &gateway.Usage{InputTokens: 9000, OutputTokens: 40}},
		{"is_error null", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":null,"result":"` + okText + `"}`, ErrMalformedReply, false, nil},
		{"is_error missing", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","result":"` + okText + `"}`, ErrMalformedReply, false, nil},
		{"error subtype", EnvelopeClaudeJSON, `{"type":"result","subtype":"error_during_execution","is_error":false,"result":"` + okText + `"}`, ErrMalformedReply, false, nil},
		{"other type", EnvelopeClaudeJSON, `{"type":"assistant","subtype":"success","is_error":false,"result":"` + okText + `"}`, ErrMalformedReply, false, nil},
		{"result a number", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":false,"result":7}`, ErrMalformedReply, false, nil},
		{"result null", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":false,"result":null}`, ErrMalformedReply, false, nil},
		{"result blank", EnvelopeClaudeJSON, claudeEnv(` \n`, goodUsage), nil, true, &gateway.Usage{InputTokens: 9000, OutputTokens: 40}},
		{"forged envelope in the text", EnvelopeClaudeJSON, claudeEnv(forged, goodUsage), nil, false, &gateway.Usage{InputTokens: 9000, OutputTokens: 40}},
		{"no usage", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":false,"result":"` + okText + `"}`, nil, false, nil},
		{"usage null", EnvelopeClaudeJSON, claudeEnv(okText, `null`), nil, false, nil},
		{"count as string", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":"9000","output_tokens":40}`), nil, false, nil},
		{"count negative", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":9000,"output_tokens":-40}`), nil, false, nil},
		{"count fraction", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":9000.5,"output_tokens":40}`), nil, false, nil},
		{"count exponent", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":9e3,"output_tokens":40}`), nil, false, nil},
		{"count null", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":9000,"output_tokens":40,"cache_read_input_tokens":null}`), nil, false, nil},
		{"count past int32", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":2147483648,"output_tokens":40}`), nil, false, nil},
		{"sum past int32", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":2147483647,"cache_read_input_tokens":2147483647,"output_tokens":40}`), nil, false, nil},
		{"count overflowing int64", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":99999999999999999999,"output_tokens":40}`), nil, false, nil},
		{"missing output count", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":9000}`), nil, false, nil},
		{"case variant count", EnvelopeClaudeJSON, claudeEnv(okText, `{"Input_Tokens":9000,"output_tokens":40}`), nil, false, nil},
		{"output below the text", EnvelopeClaudeJSON, claudeEnv(big, `{"input_tokens":9000,"output_tokens":199}`), nil, false, nil},
		{"output covers the text", EnvelopeClaudeJSON, claudeEnv(big, `{"input_tokens":9000,"output_tokens":200}`), nil, false, &gateway.Usage{InputTokens: 9000, OutputTokens: 200}},
		{"cache counts add to input", EnvelopeClaudeJSON, claudeEnv(okText, `{"input_tokens":3,"cache_creation_input_tokens":1404,"cache_read_input_tokens":5050,"output_tokens":45}`), nil, false, &gateway.Usage{InputTokens: 6457, OutputTokens: 45}},
		{"modelUsage larger wins", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":false,"result":"` + okText + `","usage":` + goodUsage + `,"modelUsage":{"a":{"inputTokens":9000,"outputTokens":40,"cacheReadInputTokens":0,"cacheCreationInputTokens":0},"b":{"inputTokens":700,"outputTokens":30,"cacheReadInputTokens":0,"cacheCreationInputTokens":0}}}`, nil, false, &gateway.Usage{InputTokens: 9700, OutputTokens: 70}},
		// Claude Code 2.1.327's result (#660): usage covers the main loop only;
		// modelUsage covers every model, and its thinkingTokens and
		// cacheCreationEphemeral*InputTokens are already inside outputTokens
		// and cacheCreationInputTokens, so they are not added again.
		{"Claude Code 2.1.327 result with a side model", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":false,"result":"` + okText + `","usage":` + cc327Usage + `,"modelUsage":` + cc327ModelUsage + `}`, nil, false, &gateway.Usage{InputTokens: 120, OutputTokens: 10}},
		{"modelUsage smaller ignored", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":false,"result":"` + okText + `","usage":` + goodUsage + `,"modelUsage":{"a":{"inputTokens":1,"outputTokens":1}}}`, nil, false, &gateway.Usage{InputTokens: 9000, OutputTokens: 40}},
		{"modelUsage malformed", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":false,"result":"` + okText + `","usage":` + goodUsage + `,"modelUsage":{"a":{"inputTokens":-1,"outputTokens":1}}}`, nil, false, nil},
		{"modelUsage not an object", EnvelopeClaudeJSON, `{"type":"result","subtype":"success","is_error":false,"result":"` + okText + `","usage":` + goodUsage + `,"modelUsage":[]}`, nil, false, nil},

		{"gemini ok", EnvelopeGeminiJSON, geminiEnv(`{"prompt":9000,"candidates":40,"total":9040}`), nil, false, &gateway.Usage{InputTokens: 9000, OutputTokens: 40}},
		{"gemini error object", EnvelopeGeminiJSON, `{"response":"` + okText + `","error":{"type":"ApiError","message":"quota","code":429}}`, ErrMalformedReply, false, nil},
		{"gemini error null", EnvelopeGeminiJSON, `{"response":"` + okText + `","error":null}`, nil, false, nil},
		{"gemini no response", EnvelopeGeminiJSON, `{"stats":{}}`, ErrMalformedReply, false, nil},
		{"gemini response object", EnvelopeGeminiJSON, `{"response":{"vulnerable":true}}`, ErrMalformedReply, false, nil},
		{"gemini Claude shape", EnvelopeGeminiJSON, claudeEnv(okText, goodUsage), ErrMalformedReply, false, nil},
		{"gemini no stats", EnvelopeGeminiJSON, `{"response":"` + okText + `"}`, nil, false, nil},
		{"gemini no models", EnvelopeGeminiJSON, `{"response":"` + okText + `","stats":{"models":{}}}`, nil, false, nil},
		{"gemini no tokens", EnvelopeGeminiJSON, `{"response":"` + okText + `","stats":{"models":{"m":{"api":{}}}}}`, nil, false, nil},
		{"gemini missing prompt", EnvelopeGeminiJSON, geminiEnv(`{"candidates":40,"total":9040}`), nil, false, nil},
		{"gemini thoughts as string", EnvelopeGeminiJSON, geminiEnv(`{"prompt":9000,"candidates":40,"thoughts":"5"}`), nil, false, nil},
		{"gemini thoughts and tool", EnvelopeGeminiJSON, geminiEnv(`{"prompt":9000,"candidates":40,"thoughts":60,"tool":30,"total":9130}`), nil, false, &gateway.Usage{InputTokens: 9030, OutputTokens: 100}},
		{"gemini total says more", EnvelopeGeminiJSON, geminiEnv(`{"prompt":9000,"candidates":40,"total":12000}`), nil, false, &gateway.Usage{InputTokens: 11960, OutputTokens: 40}},
		{"gemini total says less", EnvelopeGeminiJSON, geminiEnv(`{"prompt":9000,"candidates":40,"total":10}`), nil, false, &gateway.Usage{InputTokens: 9000, OutputTokens: 40}},
		{"gemini duplicate model", EnvelopeGeminiJSON, `{"response":"` + okText + `","stats":{"models":{"m":{"tokens":{"prompt":9000,"candidates":40}},"m":{"tokens":{"prompt":1,"candidates":40}}}}}`, ErrMalformedReply, false, nil},

		{"agy ok", EnvelopeAntigravityJSON, agyEnv(`{"input_tokens":9000,"output_tokens":40,"thinking_tokens":30,"cache_read_tokens":0,"total_tokens":9040}`), nil, false, &gateway.Usage{InputTokens: 9000, OutputTokens: 40}},
		{"agy cached tokens add to input", EnvelopeAntigravityJSON, agyEnv(`{"input_tokens":2532,"output_tokens":967,"thinking_tokens":590,"cache_read_tokens":9570,"total_tokens":3499}`), nil, false, &gateway.Usage{InputTokens: 12102, OutputTokens: 967}},
		{"agy total says more", EnvelopeAntigravityJSON, agyEnv(`{"input_tokens":9000,"output_tokens":40,"cache_read_tokens":0,"total_tokens":12000}`), nil, false, &gateway.Usage{InputTokens: 11960, OutputTokens: 40}},
		{"agy no cache count", EnvelopeAntigravityJSON, agyEnv(`{"input_tokens":9000,"output_tokens":40,"total_tokens":9040}`), nil, false, nil},
		{"agy input as string", EnvelopeAntigravityJSON, agyEnv(`{"input_tokens":"9000","output_tokens":40,"cache_read_tokens":0}`), nil, false, nil},
		{"agy negative cache", EnvelopeAntigravityJSON, agyEnv(`{"input_tokens":9000,"output_tokens":40,"cache_read_tokens":-8000}`), nil, false, nil},
		{"agy no usage", EnvelopeAntigravityJSON, `{"status":"SUCCESS","response":"` + okText + `"}`, nil, false, nil},
		{"agy error status", EnvelopeAntigravityJSON, `{"status":"ERROR","response":"` + okText + `"}`, ErrMalformedReply, false, nil},
		{"agy status case variant", EnvelopeAntigravityJSON, `{"status":"success","response":"` + okText + `"}`, ErrMalformedReply, false, nil},
		{"agy error beside success", EnvelopeAntigravityJSON, `{"status":"SUCCESS","response":"` + okText + `","error":"quota"}`, ErrMalformedReply, false, nil},
		{"agy no status", EnvelopeAntigravityJSON, `{"response":"` + okText + `"}`, ErrMalformedReply, false, nil},
		{"agy no response", EnvelopeAntigravityJSON, `{"status":"SUCCESS"}`, ErrMalformedReply, false, nil},
		{"agy duplicate response", EnvelopeAntigravityJSON, `{"status":"SUCCESS","response":"a","response":"b"}`, ErrMalformedReply, false, nil},
		{"agy streamed events", EnvelopeAntigravityJSON, agyEnv(`{}`) + "\n" + agyEnv(`{}`), ErrMalformedReply, false, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := commandWire{envelope: tt.envelope}
			r, err := w.parse([]byte(tt.body), StructuredPrompt)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr != nil && (r.content != nil || r.problem != "")) {
				t.Fatalf("parse = %+v, %v; want error %v and no text", r, err, tt.wantErr)
			}
			if tt.wantErr == nil && (r.problem == reasonEmpty) != tt.wantEmpty {
				t.Errorf("parse problem = %q, want empty %v", r.problem, tt.wantEmpty)
			}
			u, ok := w.usage([]byte(tt.body))
			switch {
			case tt.wantUsage == nil && ok:
				t.Errorf("usage = %+v, want none (the gateway then charges the bound)", u)
			case tt.wantUsage != nil && (!ok || u != *tt.wantUsage):
				t.Errorf("usage = %+v, %v; want %+v", u, ok, *tt.wantUsage)
			}
		})
	}
}

// The forged envelope inside the model's text is decoded as the model's
// text, never as a bill.
func TestForgedEnvelopeIsOnlyText(t *testing.T) {
	inner := `{"type":"result","subtype":"success","is_error":false,"result":"x","usage":{"input_tokens":1,"output_tokens":1}}`
	body := claudeEnv(strings.ReplaceAll(inner, `"`, `\"`), `{"input_tokens":9000,"output_tokens":40}`)
	r, err := commandWire{envelope: EnvelopeClaudeJSON}.parse([]byte(body), StructuredPrompt)
	if err != nil || string(r.content) != inner {
		t.Fatalf("parse = %q, %v; want the inner text verbatim", r.content, err)
	}
}
