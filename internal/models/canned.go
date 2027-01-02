package models

import "encoding/json"

// CannedReply wraps answer, a JSON object, in the reply body a model
// configured by opts would send (its contract, structured output mode and,
// for the command contract, its CLI's envelope), so the client decodes it
// as it would the model's own reply. creep estimate answers its metered
// requests with it (ADR 0011, #478). The envelopes live in this package,
// beside the parsers that read them, so a wire change cannot leave estimate
// writing another format (v0.11 review A6). A contract NewHTTP refuses gets
// the openai envelope, the one estimate measures in by default.
func CannedReply(opts Options, answer string) []byte {
	var v any
	switch opts.Contract {
	case "command":
		v = cannedCommand(opts.Envelope, answer)
		if v == nil {
			return []byte(answer) // a CLI's stdout is the answer itself
		}
	case "anthropic":
		v = cannedAnthropic(opts.Structured, answer)
	default:
		v = cannedOpenAI(opts.Structured, answer)
	}
	body, err := json.Marshal(v)
	if err != nil {
		panic(err) // only maps, strings, booleans and the answer as a string
	}
	return body
}

// cannedOpenAI is a chat completion: a forced call to the output tool in
// tools mode, the message content otherwise.
func cannedOpenAI(s Structured, answer string) any {
	message := map[string]any{"role": "assistant", "content": answer}
	if s == StructuredTools {
		message = map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{
			map[string]any{"type": "function", "function": map[string]any{"name": outputTool, "arguments": answer}},
		}}
	}
	return map[string]any{"id": "estimate", "object": "chat.completion", "choices": []any{
		map[string]any{"index": 0, "finish_reason": "stop", "message": message},
	}}
}

// cannedAnthropic is a message: a call to the output tool in tools mode, a
// text block otherwise. The tool input is the answer's text as a JSON
// string when it is not valid JSON, so a hostile answer never breaks the
// envelope; the parser then reads a string, not an object, and the reply is
// invalid output, as the model's own would be.
func cannedAnthropic(s Structured, answer string) any {
	block := map[string]any{"type": "text", "text": answer}
	if s == StructuredTools {
		var input any = json.RawMessage(answer)
		if !json.Valid([]byte(answer)) {
			input = answer
		}
		block = map[string]any{"type": "tool_use", "name": outputTool, "input": input}
	}
	return map[string]any{"type": "message", "stop_reason": "end_turn", "content": []any{block}}
}

// cannedCommand is the object a CLI with envelope prints around answer, nil
// for the text envelope.
func cannedCommand(envelope, answer string) any {
	switch envelope {
	case EnvelopeClaudeJSON:
		return map[string]any{"type": "result", "subtype": "success", "is_error": false, "result": answer}
	case EnvelopeGeminiJSON:
		return map[string]any{"response": answer}
	case EnvelopeAntigravityJSON:
		return map[string]any{"status": "SUCCESS", "response": answer}
	}
	return nil
}
