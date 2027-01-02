package cli

import (
	"context"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/config"
	"github.com/Ludocius/creep/internal/discover"
	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/planner"
	"github.com/Ludocius/creep/internal/reader"
)

// noRequestMark is a phrase only the no-request note holds, at every tier.
const noRequestMark = "No request handler is known for this code"

// labelModel is a fakeModel whose discovery calls the function at lines
// 3 to 5 of every repository file an entry point of one kind, and which
// keeps each reader request.
type labelModel struct {
	fakeModel
	kind string // "" proposes no entry
	read []string
}

func (m *labelModel) send(ctx context.Context, c gateway.Call) (*gateway.Reply, error) {
	if answer, ok := discoveryAnswer(c.Payload, false); ok {
		canary, _, _, _ := canaryAt(discoverySections(userContent(c.Payload)))
		for i := range discoverySections(userContent(c.Payload)) {
			if i != canary && m.kind != "" {
				answer["entries"] = append(answer["entries"].([]any), map[string]any{"file": i, "start": 3, "end": 5, "kind": m.kind})
			}
		}
		body, err := chatReply(answer)
		return &gateway.Reply{ID: "fake", Status: 200, Body: body}, err
	}
	if c.Purpose == "reader" {
		m.read = append(m.read, string(c.Payload))
	}
	return m.fakeModel.send(ctx, c)
}

// #843, ADR 0051: the reader is told who the attacker is only when creep
// saw no request handler in the file. The entry kind comes from a model
// that reads hostile code, so a web handler it labels "cli" still gets no
// note when the file shows a request sign.
func TestNoRequestNoteIsWithheldFromHandlers(t *testing.T) {
	const tool = "import os\n\ndef clean(path):\n    path = path.strip()\n    os.remove(path)\n"
	const handler = "from flask import request\n\ndef clean():\n    path = request.args['p']\n    os.remove(path)\n"
	tests := []struct {
		name, src, kind string
		note            bool
	}{
		{"library, no entry", tool, "", true},
		{"command-line tool", tool, "cli", true},
		{"other entry", tool, "other", true},
		{"handler the model names http", tool, "http", false},
		{"message consumer", tool, "message", false},
		{"rpc method", tool, "rpc", false},
		{"web handler labeled cli", handler, "cli", false},
		{"web handler with no entry", handler, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"clean.py": tt.src}, "")
			m := &labelModel{kind: tt.kind, fakeModel: fakeModel{verdict: map[string]string{"path_traversal": "inconclusive"}}}
			deps := fakeDeps(&m.fakeModel, calibrate.TierM)
			deps.connect = func(*config.Resolved, string, io.Writer) (modelLink, error) {
				return modelLink{send: m.send, close: func() error { return nil }}, nil
			}
			if code, out, errOut := runScanWith(deps, "scan", "--config", cfg); code != exitcode.Incomplete {
				t.Fatalf("scan exit %d\n%s\n%s", code, out, errOut)
			}
			if len(m.read) == 0 {
				t.Fatal("the reader read nothing")
			}
			for _, body := range m.read {
				if got := strings.Contains(body, noRequestMark); got != tt.note {
					t.Errorf("note sent %v, want %v", got, tt.note)
				}
			}
			const sentence = "in code with no request handler creep could see"
			if got := strings.Contains(readStateFile(t, "report.md"), sentence); got != tt.note {
				t.Errorf("report.md says why %v, want %v", got, tt.note)
			}
			if strings.Contains(readStateFile(t, "report.json"), "equest_handler") {
				t.Error("report v1 gained a field")
			}
		})
	}
}

// #843, ADR 0051: a helper's sink in a file with a known handler goes out
// as before the ADR, from the sink's own line, with no note and without the
// signature around it. The same helper in a library gets both.
func TestHelperInHandlerFileKeepsItsRequest(t *testing.T) {
	const helper = "package a\n\nfunc route() string {\n\treturn work()\n}\n\nfunc clean(path string) {\n\tpath = trim(path)\n\tos.Remove(path)\n}\n"
	tests := []struct {
		name, src, kind string
		header          string
	}{
		{"entry the model names", helper, "http", "source line 9, sink line 9"},
		{"request sign", "// request.args\n" + helper, "", "source line 10, sink line 10"},
		{"library", helper, "", "source line 7, sink line 9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := scanRepo(t, map[string]string{"clean.go": tt.src}, "")
			m := &labelModel{kind: tt.kind}
			deps := fakeDeps(&m.fakeModel, calibrate.TierM)
			deps.connect = func(*config.Resolved, string, io.Writer) (modelLink, error) {
				return modelLink{send: m.send, close: func() error { return nil }}, nil
			}
			if code, out, errOut := runScanWith(deps, "scan", "--config", cfg); code != exitcode.OK {
				t.Fatalf("scan exit %d\n%s\n%s", code, out, errOut)
			}
			if len(m.read) != 1 || !strings.Contains(m.read[0], tt.header) {
				t.Fatalf("want one reader call with %q, got %q", tt.header, m.read)
			}
			if got, library := strings.Contains(m.read[0], noRequestMark), tt.name == "library"; got != library {
				t.Errorf("note sent %v, want %v", got, library)
			}
		})
	}
}

// Each planned step pays for the note when one sink may carry it, once per
// sample, and nothing when every file handles requests.
func TestNoRequestBudget(t *testing.T) {
	scan := func(files ...discover.File) repoScan {
		rs := repoScan{res: discover.Result{Files: files}}
		for i := range files {
			rs.res.Sinks = append(rs.res.Sinks, discover.Sink{File: discover.FileID(i)}) //nolint:gosec // G115: two files
		}
		return rs
	}
	handler := discover.File{Coverage: discover.CoverageReadFull, Requests: true}
	library := discover.File{Coverage: discover.CoverageReadFull}
	for _, tier := range []reader.Tier{reader.TierS, reader.TierM, reader.TierL} {
		note := reader.NoRequestNoteTokens(tier)
		if note == 0 {
			t.Fatalf("tier %s has no note budget", tier)
		}
		tests := []struct {
			name    string
			rs      repoScan
			step    uint32
			samples int
			want    int
		}{
			{"handlers only", scan(handler, handler), 10, 1, 10},
			{"one library file", scan(handler, library), 10, 1, 10 + note},
			{"three samples", scan(library), 10, 3, 10 + 3*note},
			{"zero step stays zero", scan(library), 0, 1, 0},
		}
		for _, tt := range tests {
			b := noRequestBudget(planner.Budget{Tokens: math.MaxUint32, StepTokens: tt.step}, tt.rs, tier, tt.samples, gateway.PriceCommandBound)
			if int(b.StepTokens) != tt.want {
				t.Errorf("%s, tier %s: step %d, want %d", tt.name, tier, b.StepTokens, tt.want)
			}
		}
	}
}
