package cli

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/presets"
)

// newModelCommand opens the configured model CLI. model.run and model.env
// come only from operator layers (the project file cannot set them), and a
// program inside the current directory, the scanned repository, is refused.
func newModelCommand(m config.Model, getenv func(string) string) (*gateway.Command, error) {
	repo, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	return gateway.NewCommand(gateway.CommandOptions{
		Run: m.Run, Env: m.Env, Getenv: getenv, RepoDir: repo,
		Timeout:        time.Duration(m.TimeoutSeconds) * time.Second,
		MaxOutputBytes: m.MaxOutputBytes,
	})
}

// sessionModelOptions are the scan's model settings for either contract.
// Only HTTP contracts read CREEP_API_KEY; a CLI gets keys via model.env.
func sessionModelOptions(m config.Model, cmd *gateway.Command, send models.SendFunc) (models.Options, error) {
	if m.Contract != "command" {
		key, err := models.KeyFromEnv(os.Getenv)
		if err != nil {
			return models.Options{}, err
		}
		return modelOptions(m, key, send), nil
	}
	if cmd == nil {
		return models.Options{}, errors.New("contract command: the model command is not open")
	}
	return commandModelOptions(m, cmd.Endpoint(), send), nil
}

// commandModelOptions mirror modelOptions for a CLI at endpoint (the
// gateway command's): the schema travels in the prompt, so the only
// structured mode is the prompt. estimate measures with the same options.
func commandModelOptions(m config.Model, endpoint string, send models.SendFunc) models.Options {
	name := m.Name
	if name == "" {
		name = "command"
	}
	return models.Options{
		Contract: "command", Endpoint: endpoint, Model: name,
		Structured: models.StructuredPrompt, MaxOutputTokens: replyTokens, Retries: scanRetries,
		Envelope: commandEnvelope(m), Send: send,
	}
}

// commandEnvelope is how the model CLI wraps its reply on stdout: the
// preset's output (#561), which config only sets when model.run is the
// preset's own command line (a preset next to another model.run is an
// error). An operator's own model.run, or an unknown preset, has none, so
// its calls are charged the #488 bound.
func commandEnvelope(m config.Model) string {
	if m.Preset == "" {
		return models.EnvelopeText
	}
	p, err := presets.Lookup(m.Preset)
	if err != nil {
		return models.EnvelopeText
	}
	return p.Output
}

// modelPricing is how the gateway charges, and the planner and estimate
// count, the scan's model calls: HTTP, a model CLI with a usage envelope
// (#561), or one charged the #488 bound. It comes from operator config
// only, never from the scanned repository (ADR 0001).
func modelPricing(m config.Model) gateway.Pricing {
	switch {
	case m.Contract != "command":
		return gateway.PriceHTTP
	case commandEnvelope(m) != models.EnvelopeText:
		return gateway.PriceCommandReported
	}
	return gateway.PriceCommandBound
}

// checkTools runs the tool canary on a command model before anything from
// the repository is sent. It uses the link's own send, not the recording
// cache, so the trap always reaches the CLI. A replayed run starts no
// program, so it has nothing to check.
func checkTools(ctx context.Context, canary *models.Canary, m config.Model, link modelLink) error {
	if link.command == nil {
		return nil
	}
	h, err := models.NewHTTP(commandModelOptions(m, link.command.Endpoint(), link.send))
	if err != nil {
		return err
	}
	return canary.Check(ctx, h, link.command)
}
