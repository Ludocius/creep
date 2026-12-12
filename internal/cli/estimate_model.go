package cli

import (
	"encoding/json"
	"os"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/models"
)

// unresolvedCommand stands for a model CLI estimate cannot resolve: the
// scan would refuse to start it, so no recording can match it either.
const unresolvedCommand = "command://unresolved"

// measureModel is the scan's model client with send in place of the
// gateway and no key: the scan's contract, endpoint, name and options, so
// each request body, request cache key and calibration cache key is the
// scan's own (#478). A model CLI is measured as itself, at the gateway
// command's endpoint, resolved without starting the program.
func measureModel(m config.Model, send models.SendFunc) (*models.HTTP, error) {
	return models.NewHTTP(measureOptions(m, send))
}

func measureOptions(m config.Model, send models.SendFunc) models.Options {
	m.Contract = measureContract(m)
	if m.Contract == "command" {
		return commandModelOptions(m, commandEndpointOf(m), send)
	}
	if m.Endpoint == "" {
		m.Endpoint = "http://estimate.invalid"
	}
	if m.Name == "" {
		m.Name = "model"
	}
	return modelOptions(m, models.Key{}, send)
}

// measureContract is the wire format estimate measures in: the scan's,
// or openai when the config names none the scan could use.
func measureContract(m config.Model) string {
	switch m.Contract {
	case "anthropic", "command":
		return m.Contract
	}
	return "openai"
}

// commandEndpointOf is the endpoint the scan's model command would have.
// newModelCommand only resolves the program path; nothing is started.
func commandEndpointOf(m config.Model) string {
	cmd, err := newModelCommand(m, os.Getenv)
	if err != nil {
		return unresolvedCommand
	}
	return cmd.Endpoint()
}

// scanRetries is how often the scan retries an invalid reply: each retry
// is one more call, which estimate counts as a bound, not a prediction.
func scanRetries() int {
	return modelOptions(config.Model{}, models.Key{}, nil).Retries
}

// cannedReply wraps answer, a JSON object, in the reply body of contract,
// so the model client decodes it as it would the model's own reply.
func cannedReply(contract, answer string) []byte {
	var v any
	switch contract {
	case "command":
		return []byte(answer) // a CLI's stdout is the answer itself
	case "anthropic":
		// "output" is the tool the anthropic contract asks the model to call.
		v = map[string]any{"type": "message", "stop_reason": "end_turn", "content": []any{
			map[string]any{"type": "tool_use", "name": "output", "input": json.RawMessage(answer)},
		}}
	default:
		v = map[string]any{"id": "estimate", "object": "chat.completion", "choices": []any{
			map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": answer}},
		}}
	}
	body, err := json.Marshal(v)
	if err != nil {
		panic(err) // only maps, strings and a constant JSON object
	}
	return body
}
