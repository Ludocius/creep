package reader

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/Ludocius/creep/internal/gateway/gatewaytest"
	"github.com/Ludocius/creep/internal/models"
)

// clientMaker builds the reader's model client around a send function.
type clientMaker func(models.SendFunc) (*models.HTTP, error)

// replayCommandEndpoint is the command endpoint a command fixture replays
// against: the command contract's request body holds neither the endpoint
// nor the model, so any well-formed one gives the recorded keys.
const replayCommandEndpoint = "command://replay-0000000000000000"

// commandNote is the header note of a tier recorded from a model CLI (#385).
const commandNote = "Recorded live on the maintainer's machine from the logged-in model CLI of the embedded %s preset, " +
	"through the gateway (EgressLog.Exec: consent, egress.log, redaction, an empty private working directory), " +
	"after the tool canary passed; base_model names the model the CLI was told to use. The reply is the CLI's stdout, reduced to the fields its parser reads when the preset prints a JSON envelope (ADR 0038 amendment, #644). " +
	"The tier is the one creep's calibration gave this model through the same preset (ADR 0038 amendment, #385). " +
	"Outcomes are what the model answered, not expected.json. Live replies vary between runs: the committed run is the reviewed one."

// commandClient is the reader's client for a command model at endpoint
// whose replies come in envelope: the schema travels in the prompt, as a
// scan sends it (no retry, one answer per hypothesis).
func commandClient(endpoint, name, envelope string) clientMaker {
	return func(send models.SendFunc) (*models.HTTP, error) {
		return models.NewHTTP(models.Options{
			Contract: "command", Endpoint: endpoint, Model: name,
			Structured: models.StructuredPrompt, MaxOutputTokens: 512, Envelope: envelope, Send: send,
		})
	}
}

func httpClient(endpoint, name string) clientMaker {
	return func(send models.SendFunc) (*models.HTTP, error) { return clientFor(endpoint, name, send) }
}

// replayClientFor builds the client a live tier was recorded with, on a
// replay endpoint.
func replayClientFor(p gatewaytest.Provenance) clientMaker {
	if p.Contract == gatewaytest.ContractCommand {
		return commandClient(replayCommandEndpoint, p.Model, p.Envelope)
	}
	return httpClient(replayEndpoint, p.Model)
}

// liveRecorder opens the live model: an HTTP endpoint, or a command model,
// which must pass the tool canary before any test-app text reaches it.
func liveRecorder(t *testing.T, live gatewaytest.LiveSettings) (clientMaker, models.SendFunc, string) {
	t.Helper()
	if live.Run == "" {
		note := liveNote
		if os.Getenv(gatewaytest.LiveRunEnv) == "" {
			note = localNote
		}
		return httpClient(live.Endpoint, live.Model), gatewaytest.Live(t, live), note
	}
	live.Reduce = models.RecordedEnvelope
	cli := gatewaytest.LiveCommand(t, live)
	newClient := commandClient(cli.Command.Endpoint(), live.Model, live.Envelope)
	h, err := newClient(cli.Exec)
	if err != nil {
		t.Fatal(err)
	}
	if err := models.NewCanary().Check(context.Background(), h, cli.Command); err != nil {
		t.Fatalf("tool canary: %v", err)
	}
	return newClient, cli.Send, fmt.Sprintf(commandNote, live.Preset)
}
