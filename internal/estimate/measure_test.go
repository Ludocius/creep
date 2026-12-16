package estimate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
)

// The meter never sends: an uncached call is counted and answered with the
// canned reply or ErrNoModelCall; a call the lookup knows is served its
// recording and counted cached, never measured as live bytes.
func TestMeterSend(t *testing.T) {
	canned := &gateway.Reply{ID: "estimate", Status: 200, Body: []byte(`{}`)}
	recorded := []byte(`{"verdict":"ok"}`)
	hit := func(gateway.Call) ([]byte, bool) { return recorded, true }
	miss := func(gateway.Call) ([]byte, bool) { return nil, false }
	call := gateway.Call{Payload: make([]byte, 450), ReserveTokens: 450 + 1024}
	tests := []struct {
		name    string
		meter   Meter
		wantErr error
		body    []byte
		cached  int
		inBytes int
	}{
		{"no lookup, no reply", Meter{}, ErrNoModelCall, nil, 0, 450},
		{"lookup misses, no reply", Meter{Lookup: miss}, ErrNoModelCall, nil, 0, 450},
		{"lookup misses, canned reply", Meter{Lookup: miss, Reply: canned}, nil, canned.Body, 0, 450},
		{"recorded", Meter{Lookup: hit, Reply: canned}, nil, recorded, 1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := tt.meter
			reply, err := m.Send(context.Background(), call)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err %v, want %v", err, tt.wantErr)
			}
			if tt.body != nil && (reply == nil || string(reply.Body) != string(tt.body)) {
				t.Fatalf("reply %+v, want body %s", reply, tt.body)
			}
			if m.Calls != 1 || m.Cached != tt.cached || m.InBytes != tt.inBytes || m.Live() != 1-tt.cached {
				t.Fatalf("measure %+v, want 1 call, %d cached, %d bytes", m.Measure, tt.cached, tt.inBytes)
			}
		})
	}
}

func TestMeasureTotals(t *testing.T) {
	tests := []struct {
		name     string
		m        Measure
		out      int
		duration time.Duration
		tokensIn int
	}{
		{"empty", Measure{}, 0, 0, 0},
		{"all cached cost nothing", Measure{Calls: 3, Cached: 3, InBytes: 0}, 0, 0, 0},
		{"live calls", Measure{Calls: 4, Cached: 1, InBytes: 900}, 3 * ReplyTokens, 3 * CallSeconds * time.Second, gateway.EstimateTokens(900)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.m.OutputTokens(); got != tt.out {
				t.Errorf("output tokens %d, want %d", got, tt.out)
			}
			if got := tt.m.Duration(); got != tt.duration {
				t.Errorf("duration %s, want %s", got, tt.duration)
			}
			if got := tt.m.InputTokens(); got != tt.tokensIn {
				t.Errorf("input tokens %d, want %d", got, tt.tokensIn)
			}
		})
	}
	a := Measure{Calls: 2, Cached: 1, InBytes: 10, Settled: 100, Headroom: 7}
	b := Measure{Calls: 3, InBytes: 5, Settled: 50, Headroom: 9}
	if got, want := a.Plus(b), (Measure{Calls: 5, Cached: 1, InBytes: 15, Settled: 150, Headroom: 9}); got != want {
		t.Fatalf("plus %+v, want %+v: counts add, headroom is the larger", got, want)
	}
	if a.Plus(b) != b.Plus(a) {
		t.Fatal("plus is not symmetric")
	}
}

// Only the contracts the scan can use are measured as themselves; any
// other value, empty or hostile, is measured as openai.
func TestContract(t *testing.T) {
	for in, want := range map[string]string{
		"anthropic": "anthropic", "command": "command", "openai": "openai",
		"": "openai", "Anthropic": "openai", "command ": "openai", "other": "openai",
	} {
		if got := Contract(config.Model{Contract: in}); got != want {
			t.Errorf("Contract(%q) = %q, want %q", in, got, want)
		}
	}
}

// The canned reply carries the answer in each contract's own envelope and
// only there; a hostile answer stays JSON data, never breaking the envelope.
func TestCannedReply(t *testing.T) {
	const answer = `{"verdict":"ok","evidence":["\"}]}"]}`
	if got := string(CannedReply("command", answer)); got != answer {
		t.Fatalf("command reply %q, want the answer itself", got)
	}
	var anth struct {
		Content []struct {
			Type  string          `json:"type"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
	}
	if err := json.Unmarshal(CannedReply("anthropic", answer), &anth); err != nil {
		t.Fatal(err)
	}
	if len(anth.Content) != 1 || anth.Content[0].Type != "tool_use" || anth.Content[0].Name != "output" || string(anth.Content[0].Input) != answer {
		t.Fatalf("anthropic reply %+v", anth)
	}
	for _, contract := range []string{"openai", ""} {
		var oai struct {
			Choices []struct {
				Message struct {
					Content string `json:"content"`
				} `json:"message"`
			} `json:"choices"`
		}
		if err := json.Unmarshal(CannedReply(contract, answer), &oai); err != nil {
			t.Fatal(err)
		}
		if len(oai.Choices) != 1 || oai.Choices[0].Message.Content != answer {
			t.Fatalf("%q reply %+v", contract, oai)
		}
	}
}

func TestBadRequest(t *testing.T) {
	tests := []struct {
		err  error
		want bool
	}{
		{nil, false},
		{ErrNoModelCall, false},
		{models.ErrInvalidOutput, false},
		{fmt.Errorf("build: %w", models.ErrRequest), true},
		{fmt.Errorf("options: %w", models.ErrOptions), true},
	}
	for _, tt := range tests {
		if got := BadRequest(tt.err); got != tt.want {
			t.Errorf("BadRequest(%v) = %v, want %v", tt.err, got, tt.want)
		}
	}
}
