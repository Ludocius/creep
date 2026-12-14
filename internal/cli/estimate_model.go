package cli

import (
	"context"
	"encoding/json"
	"os"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/reader"
	"github.com/Ludocius/creep/internal/recipe"
	"github.com/Ludocius/creep/internal/redact"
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

// command reports whether the scan's model is a CLI, which runs the tool
// canary and is charged by its own rule (#488, #561).
func (est *estimateRun) command() bool {
	return measureContract(est.cfg.Model) == "command"
}

// pricing is how the gateway charges, and estimate and the planner count,
// the scan's calls in the contract estimate measures.
func (est *estimateRun) pricing() gateway.Pricing {
	m := est.cfg.Model
	m.Contract = measureContract(m)
	return modelPricing(m)
}

// measureCanary counts the tool canary a scan through a command model
// sends once before calibration: at the gateway's command charge it costs
// CommandOverheadTokens like any call (#488). It builds the trap request
// and sends nothing; an HTTP model runs no canary.
func (est *estimateRun) measureCanary(ctx context.Context) (requestMeasure, error) {
	if !est.command() {
		return requestMeasure{}, nil
	}
	m := &meter{}
	model, err := measureModel(est.cfg.Model, m.send)
	if err != nil {
		return requestMeasure{}, err
	}
	call, err := models.CanaryCall(model)
	if err != nil {
		return requestMeasure{}, err
	}
	_, _ = m.send(ctx, call) // the meter counts it and answers errNoModelCall
	return m.requestMeasure, nil
}

// inconclusiveAnswer is a valid reader answer, so a recipe check asks both
// fixtures; the verdict does not change what is sent.
const inconclusiveAnswer = `{"verdict":"inconclusive","evidence":[],"confidence":0}`

// measureRecipeChecks counts the fixture calls a scan sends to check each
// installed recipe at rtier before discovery (ADR 0028): two reader calls
// per recipe file, through the scan's model and the run-state cache, once
// per scan whatever --stability is. At a command model's charge each costs
// CommandOverheadTokens, which the old reservation headroom used to hide
// (#488). Nothing is sent: the meter answers.
func (est *estimateRun) measureRecipeChecks(ctx context.Context, red *redact.Redactor, rtier reader.Tier) (requestMeasure, error) {
	if len(est.installed) == 0 {
		return requestMeasure{}, nil
	}
	m := est.answering(inconclusiveAnswer)
	model, err := measureModel(est.cfg.Model, m.send)
	if err != nil {
		return requestMeasure{}, err
	}
	checker := recipe.Checker{Model: model, Redactor: red, Tier: rtier}
	for _, in := range est.installed {
		// A recipe that fails its fixtures fails the scan; the estimate
		// still counts what the check sends.
		if _, _, err := checker.Load(context.WithoutCancel(ctx), in.Data, checkRecipePoC); badRequest(err) {
			return requestMeasure{}, err
		}
	}
	return m.requestMeasure, nil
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
