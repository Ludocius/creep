package cli

import (
	"context"
	"os"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/estimate"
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
	m.Contract = estimate.Contract(m)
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

// command reports whether the scan's model is a CLI, which runs the tool
// canary and is charged by its own rule (#488, #561).
func (est *estimateRun) command() bool {
	return estimate.Contract(est.cfg.Model) == "command"
}

// pricing is how the gateway charges, and estimate and the planner count,
// the scan's calls in the contract estimate measures.
func (est *estimateRun) pricing() gateway.Pricing {
	m := est.cfg.Model
	m.Contract = estimate.Contract(m)
	return modelPricing(m)
}

// measureCanary counts the tool canary a scan through a command model
// sends once before calibration: at the gateway's command charge it costs
// CommandOverheadTokens like any call (#488). It builds the trap request
// and sends nothing; an HTTP model runs no canary.
func (est *estimateRun) measureCanary(ctx context.Context) (estimate.Measure, error) {
	if !est.command() {
		return estimate.Measure{}, nil
	}
	m := &estimate.Meter{}
	model, err := measureModel(est.cfg.Model, m.Send)
	if err != nil {
		return estimate.Measure{}, err
	}
	call, err := models.CanaryCall(model)
	if err != nil {
		return estimate.Measure{}, err
	}
	_, _ = m.Send(ctx, call) // the meter counts it and answers estimate.ErrNoModelCall
	return m.Measure, nil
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
func (est *estimateRun) measureRecipeChecks(ctx context.Context, red *redact.Redactor, rtier reader.Tier) (estimate.Measure, error) {
	if len(est.installed) == 0 {
		return estimate.Measure{}, nil
	}
	m := est.answering(inconclusiveAnswer)
	model, err := measureModel(est.cfg.Model, m.Send)
	if err != nil {
		return estimate.Measure{}, err
	}
	checker := recipe.Checker{Model: model, Redactor: red, Tier: rtier}
	for _, in := range est.installed {
		// A recipe that fails its fixtures fails the scan; the estimate
		// still counts what the check sends.
		if _, _, err := checker.Load(context.WithoutCancel(ctx), in.Data, checkRecipePoC); estimate.BadRequest(err) {
			return estimate.Measure{}, err
		}
	}
	return m.Measure, nil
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
