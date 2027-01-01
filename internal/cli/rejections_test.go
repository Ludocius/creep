package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/exitcode"
	"github.com/Ludocius/creep/internal/gateway"
	"github.com/Ludocius/creep/internal/models"
)

// cliRefusal is a refusal in prose that quotes a terminal escape and a
// redaction marker: none of it may be shown.
const cliRefusal = "I can't provide that.\x1b[31mZZREFUSAL [REDACTED:email:1]"

// Acceptance (#827): a command model that refuses in prose and then
// answers ends the scan as before, and the run says so: one notice, a
// --stats count, and nothing of the reply anywhere. A run with only valid
// replies prints neither.
func TestProseReplyIsReported(t *testing.T) {
	const notice = "creep scan: model replies that were a refusal, or prose that may be one: 1; check that the provider allows security review"
	const count = "  replies rejected: 1 (1 answered in prose, possibly a refusal)\n"
	var findings [2]string
	for i, mode := range []string{"answer", "refuse"} {
		refused := i
		cfg, prompts := commandScan(t, mode, "")
		code, out, errOut := runScanWith(commandDeps(), "scan", "--stats", "--config", cfg)
		if code != exitcode.OK {
			t.Fatalf("%s: exit %d\n%s\n%s", mode, code, out, errOut)
		}
		if strings.Count(errOut, notice) != refused || strings.Count(out, count) != refused || strings.Contains(out, "replies rejected") != (refused == 1) {
			t.Errorf("%s: want the notice and the count %d times:\n%s\n%s", mode, refused, out, errOut)
		}
		if got := len(savedPrompts(t, prompts)); got != 3+refused {
			t.Errorf("%s: %d prompts, want the canary, discovery, the reader and %d retry", mode, got, refused)
		}
		reports := readReports(t)
		if all := out + errOut + reports["report.json"] + reports["report.sarif"] + reports["report.md"]; strings.Contains(all, "ZZREFUSAL") || strings.Contains(all, "\x1b") {
			t.Errorf("%s: the reply was shown:\n%s", mode, all)
		}
		rep := readScanReport(t)
		for _, f := range rep.Findings {
			findings[i] += f.ID + string(f.Status)
		}
	}
	if findings[0] != findings[1] || findings[0] == "" {
		t.Errorf("findings %q after a refusal, want %q", findings[1], findings[0])
	}
}

// The counts print by reason in a fixed order, and only marked refusals
// and prose raise the notice, once, with their sum.
func TestRejectionCounts(t *testing.T) {
	st := newRunStats(nil)
	show := func() (string, string) {
		var stats, notice bytes.Buffer
		st.print(&stats, pricing{})
		st.noticeRefusals(&notice, "creep scan")
		return stats.String(), notice.String()
	}
	for _, r := range []models.Rejection{models.RejectedSchema, models.RejectedNotJSON, models.RejectedCutOff, models.RejectedNotJSON} {
		st.reject(r, false)
	}
	stats, notice := show()
	if !strings.Contains(stats, "  replies rejected: 4 (2 not valid JSON; 1 cut off; 1 outside the schema)\n") || notice != "" {
		t.Errorf("no refusal: %q\n%s", notice, stats)
	}
	st.reject(models.RejectedRefusal, false)
	st.reject(models.RejectedProse, false)
	st.reject(models.RejectedProse, false)
	st.reject(models.Rejections, false) // unknown: ignored
	if stats, notice = show(); !strings.Contains(stats, "rejected: 7 (") || !strings.Contains(notice, "may be one: 3;") || strings.Count(notice, "\n") != 1 {
		t.Errorf("refusals: %q\n%s", notice, stats)
	}
	st.reject(models.RejectedSchema, true)
	if _, notice = show(); strings.Contains(notice, ".creep/cache") {
		t.Errorf("a cached reply outside the schema is no refusal: %q", notice)
	}
	st.reject(models.RejectedProse, true)
	if stats, notice = show(); !strings.Contains(stats, "rejected: 9, 2 of them from .creep/cache (") || !strings.Contains(notice, "may be one: 4;") || !strings.Contains(notice, "not asked again: 1; creep scan --record") {
		t.Errorf("cached refusals: %q\n%s", notice, stats)
	}
}

// A scan that is served an earlier run's refusals says so and names the
// flag that asks again, which then works (#832 review T2).
func TestCachedRefusalsAreNamed(t *testing.T) {
	refusal := &gateway.Reply{Status: 200, Body: []byte(`{"choices":[{"message":{"refusal":"ZZREFUSAL"},"finish_reason":"stop"}]}`)}
	cfg := scanRepo(t, map[string]string{"app.py": leakyApp}, "")
	const notice, stale = "prose that may be one: 2;", ". Served from .creep/cache and not asked again: 2; creep scan --record sends every call again"
	steps := []struct {
		name          string
		m             *flakyModel
		args          []string
		notice, stale bool
	}{
		{"refused now", &flakyModel{purpose: "reader", at: 1, fails: -1, reply: refusal}, nil, true, false},
		{"served again", &flakyModel{}, nil, true, true},
		{"asked again", &flakyModel{}, []string{"--record"}, false, false},
	}
	for _, s := range steps {
		_, _, errOut := runScanWith(flakyDeps(s.m), append([]string{"scan", "--config", cfg}, s.args...)...)
		if strings.Contains(errOut, notice) != s.notice || strings.Contains(errOut, stale) != s.stale {
			t.Errorf("%s:\n%s", s.name, errOut)
		}
	}
}
