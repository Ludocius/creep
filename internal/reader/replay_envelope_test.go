package reader

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/gateway/gatewaytest"
	"github.com/Ludocius/creep/internal/models"
	"github.com/Ludocius/creep/internal/state"
)

// envelopeAnswer is the model's text every synthetic CLI call returns:
// valid on any slice, so its outcome does not depend on the hypothesis.
const envelopeAnswer = `{"verdict":"inconclusive","evidence":[],"confidence":40}`

// syntheticStdout is what a CLI prints for call n through envelope, with
// the session fields of a real run; every third call is an error result,
// whose refusal must replay too. No CLI runs.
func syntheticStdout(envelope string, n int) []byte {
	text, id := strconv.Quote(envelopeAnswer), strconv.Quote("00000000-0000-4000-8000-00000000000"+strconv.Itoa(n%10))
	failed := n%3 == 2
	if envelope == models.EnvelopeGeminiJSON {
		errField := `null`
		if failed {
			errField = `{"type":"Error","message":"synthetic failure","code":1}`
		}
		return []byte(`{"session_id":` + id + `,"response":` + text + `,"error":` + errField + `,"stats":{"models":{"gemini-2.5-pro":` +
			`{"api":{"totalRequests":1,"totalLatencyMs":3120},"tokens":{"prompt":6890,"candidates":52,"total":7131,"cached":4680,"thoughts":189,"tool":0}}}}}`)
	}
	isError := strconv.FormatBool(failed)
	return []byte(`{"type":"result","subtype":"success","is_error":` + isError + `,"duration_ms":2763,"num_turns":1,"result":` + text +
		`,"session_id":` + id + `,"total_cost_usd":0.0213,"usage":{"input_tokens":3,"cache_creation_input_tokens":1404,` +
		`"cache_read_input_tokens":5050,"output_tokens":45,"service_tier":"standard"},"modelUsage":{"claude-sonnet-5-5":` +
		`{"inputTokens":3,"outputTokens":45,"cacheReadInputTokens":5050,"cacheCreationInputTokens":1404,"costUSD":0.0213}},` +
		`"uuid":` + id + `}`)
}

// syntheticCLI answers like LiveCLI.Send on a preset with envelope: the
// synthetic stdout, reduced and checked as a live recording stores it.
func syntheticCLI(envelope string) models.SendFunc {
	n := 0
	return func(_ context.Context, _ gateway.Call) (*gateway.Reply, error) {
		n++
		return gatewaytest.RecordedCommandReply(envelope, models.RecordedEnvelope, &gateway.Reply{Body: syntheticStdout(envelope, n)})
	}
}

// Acceptance (#644): a command recording made through a preset's output
// envelope replays through the same envelope, named by its provenance,
// to the outcomes it recorded; its fixtures hold no session field and
// pass the hygiene check; and read as bare text they would all be refused,
// so the replay did run the envelope's parser.
func TestCommandEnvelopeRecordReplay(t *testing.T) {
	c := appCases[0]
	for _, envelope := range []string{models.EnvelopeClaudeJSON, models.EnvelopeGeminiJSON} {
		t.Run(envelope, func(t *testing.T) {
			t.Setenv(gatewaytest.LiveBaseModelEnv, "synthetic-model")
			t.Setenv(gatewaytest.LiveClientEnv, "synthetic preset, no CLI")
			dir := t.TempDir()
			live := gatewaytest.LiveSettings{Model: "synthetic-model", Preset: "synthetic", Run: "synthetic", Envelope: envelope}
			record := commandClient(replayCommandEndpoint, live.Model, envelope)
			recorded := liveOutcomes(t, openStore(t, dir, fixtureSecret), state.ModeRecord, TierM, c, record, syntheticCLI(envelope))
			path := filepath.Join(dir, "provenance.json")
			if err := gatewaytest.WriteProvenance(path, gatewaytest.LiveProvenance(live, string(TierM), "synthetic", recorded)); err != nil {
				t.Fatal(err)
			}
			p, err := gatewaytest.ReadProvenance(path)
			if err != nil || p.Envelope != envelope {
				t.Fatalf("provenance %+v, %v", p, err)
			}
			replayed := replayEnvelopeStore(t, dir, c, replayClientFor(p))
			if !maps.Equal(replayed, recorded) {
				t.Fatalf("replays to\n%v\nrecorded\n%v", replayed, recorded)
			}
			checkEnvelopeFixtures(t, dir, envelope, recorded)
			asText := replayEnvelopeStore(t, dir, c, commandClient(replayCommandEndpoint, p.Model, models.EnvelopeText))
			for key, o := range asText {
				if o != "refused: invalid answer" {
					t.Fatalf("%s read as bare text: %s", key, o)
				}
			}
		})
	}
}

// replayEnvelopeStore replays a copy of the recordings in dir, offline.
func replayEnvelopeStore(t *testing.T, dir string, c appCase, newClient clientMaker) map[string]string {
	t.Helper()
	refuse := func(context.Context, gateway.Call) (*gateway.Reply, error) {
		return nil, errors.New("replay must not call the model")
	}
	return liveOutcomes(t, openStore(t, copyFixtures(t, dir), fixtureSecret), state.ModeReplay, TierM, c, newClient, refuse)
}

// checkEnvelopeFixtures requires one hygienic recording per hypothesis
// and both an answer and a refused error result among the outcomes.
func checkEnvelopeFixtures(t *testing.T, dir, envelope string, outcomes map[string]string) {
	t.Helper()
	files := cacheFiles(t, dir)
	if len(files) != len(outcomes) || len(files) < 3 {
		t.Fatalf("%d recordings for %d outcomes", len(files), len(outcomes))
	}
	for _, name := range files {
		if err := gatewaytest.CheckCommandStoreRecording(filepath.Join(dir, "cache", name), envelope); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	var answered, refused bool
	for _, o := range outcomes {
		answered = answered || strings.HasPrefix(o, answerInconclusive)
		refused = refused || o == "refused: invalid answer"
	}
	if !answered || !refused {
		t.Fatalf("outcomes %v: want an answer and a refused error result", outcomes)
	}
}
