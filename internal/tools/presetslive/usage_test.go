package presetslive

import (
	"strings"
	"testing"
)

// Protection (#643): for a preset that names an output envelope the doctor
// step expects reported, and fails unless the consented run's one
// egress.log shows a call to the endpoint and the usage the CLI reported
// on each, never an estimate: a renamed or missing usage field, which the
// gateway charges the #488 bound, must fail the live check. pass and
// tools-on, for a CLI or HTTP model with no envelope, ignore the log.
func TestPresetsLiveReportedUsage(t *testing.T) {
	tests := []struct {
		name, expect, usage string
		code                int
		want                string // in the output
	}{
		{"every call reported", "reported", "reported", 0, "egress.log: 2 calls to " + endpoint + ", each with the usage the CLI reported"},
		{"one call estimated", "reported", "estimated", 1, "charged an estimate: the usage in the CLI's output was not read"},
		{"estimated result without its request", "reported", "stray", 1, "charged an estimate"},
		// A grep piped into grep -q would stop at the first line and fail
		// the pipe on SIGPIPE under pipefail, reading the match as none.
		{"estimated first in a long log", "reported", "early", 1, "charged an estimate"},
		{"calls to another endpoint only", "reported", "other", 1, "egress.log holds no call to " + endpoint},
		{"a call without a result", "reported", "noresult", 1, `want one result line for "id":"BBBB"`},
		{"result of a longer id", "reported", "prefix", 1, `want one result line for "id":"BBBB"`},
		{"two results for one call", "reported", "twice", 1, `want one result line for "id":"AAAA"`},
		{"a failed call", "reported", "failed", 1, `"id":"AAAA" has no reported usage`},
		{"no egress.log", "reported", "none", 1, "want one egress.log from the consented doctor run"},
		{"two run directories", "reported", "twologs", 1, "want one egress.log from the consented doctor run"},
		{"reported but a probe fails", "reported", "probe", 1, "exited 3, want 0"},
		{"no envelope: an estimate passes", "pass", "estimated", 0, "creep doctor exited 0 (pass)"},
		{"no envelope: no log passes", "pass", "none", 0, "creep doctor exited 0 (pass)"},
		{"tools-on control ignores the log", "tools-on", "estimated", 0, "creep doctor exited 3 (tools-on)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"TEST_KEY": fakeKey, "FAKE_USAGE": tt.usage}
			args := []string{"doctor", tt.expect, "TEST_KEY"}
			switch {
			case tt.expect == "tools-on":
				env["FAKE_RESULT"] = "tools"
				args = append(args, "--sandbox")
			case tt.usage == "probe": // a reported log, but doctor exits 3
				env["FAKE_RESULT"], env["FAKE_USAGE"] = "probe", "reported"
			}
			r := runPresetsScript(t, env, args...)
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d; output %q, want %q", r.code, tt.code, r.out, tt.want)
			}
			if tt.expect != "reported" && strings.Contains(r.out, "egress.log") {
				t.Errorf("expect %s read egress.log: %q", tt.expect, r.out)
			}
			checkDoctorRuns(t, r.log)
		})
	}
}

// Protection (#660): reported also compares each egress.log result line's
// tokens with the usage the CLI itself printed for that call, counted by
// the script from the raw envelope a shim kept, not by the gateway's
// reader: a reader that picks a smaller counter (cache counts, a side call
// of another model, a new input counter) under-charges the budget (threat
// model M4a) and must fail, as must a call with no envelope, an envelope
// with no readable counts, or a preset with no envelope.
func TestPresetsLiveUsageMatchesCLI(t *testing.T) {
	const match = "egress.log: the tokens of each call match the usage the CLI reported"
	gemini := "{preset: gemini, env: [TEST_KEY, GEMINI_CLI_HOME, GEMINI_MODEL]}"
	tests := []struct {
		name string
		env  map[string]string
		code int
		want string
	}{
		{"claude usage and modelUsage", nil, 0, match},
		{"claude usage only", map[string]string{"FAKE_ENVELOPE": "usageonly"}, 0, match},
		// Claude Code 2.1.327 (#660): usage covers the main loop only, and
		// modelUsage breaks each model's cache writes down by lifetime
		// inside cacheCreationInputTokens; counted twice, the check saw
		// 180 for the gateway's 120 and failed a correct charge.
		{"claude 2.1.327 result with a side model", map[string]string{"FAKE_ENVELOPE": "cc327"}, 0, match},
		// The lifetime counts are skipped only as a breakdown: past the
		// cache creation they hold, or not counts, the shape is unknown.
		{"claude cache lifetimes past cache creation", map[string]string{"FAKE_ENVELOPE": "lifetimes"}, 1, "holds no usage counts the check can read"},
		{"claude cache lifetime not a count", map[string]string{"FAKE_ENVELOPE": "lifetimefraction"}, 1, "holds no usage counts the check can read"},
		// The calls are charged in the reverse of the order the CLI ran
		// them, at different counts, so a sort missing or reversed on one
		// side fails (#666 T3).
		{"calls with different counts", map[string]string{"FAKE_USAGE": "mixed", "FAKE_ENVELOPE": "mixed"}, 0, match},
		{"claude side call of another model", map[string]string{"FAKE_ENVELOPE": "sidecall"}, 1, "differ from the usage the CLI reported (420 28, 420 28)"},
		{"claude input counter the reader skips", map[string]string{"FAKE_ENVELOPE": "newcounter"}, 1, "(input output per call: 120 8, 120 8) differ from the usage the CLI reported (125 8, 125 8)"},
		{"claude count not an integer", map[string]string{"FAKE_ENVELOPE": "fraction"}, 1, "holds no usage counts the check can read"},
		{"claude output not JSON", map[string]string{"FAKE_ENVELOPE": "garbage"}, 1, "holds no usage counts the check can read"},
		{"a call without an envelope", map[string]string{"FAKE_INVOKE": "once"}, 1, "differ from the usage the CLI reported (120 8)"},
		{"gemini per-model tokens", map[string]string{"MODEL_CONFIG": gemini, "FAKE_PROGRAM": "gemini"}, 0, match},
		{"gemini without total", map[string]string{"MODEL_CONFIG": gemini, "FAKE_PROGRAM": "gemini", "FAKE_ENVELOPE": "nototal"}, 0, match},
		{"gemini routing call of another model", map[string]string{"MODEL_CONFIG": gemini, "FAKE_PROGRAM": "gemini", "FAKE_ENVELOPE": "routing"}, 1, "differ from the usage the CLI reported (160 10, 160 10)"},
		{"preset without an envelope", map[string]string{"MODEL_CONFIG": "{preset: codex, env: [TEST_KEY]}", "FAKE_PROGRAM": "codex"}, 1, "names no output envelope"},
		{"no preset", map[string]string{"MODEL_CONFIG": "{contract: command, run: claude, env: [TEST_KEY]}"}, 1, "names no preset"},
		{"CLI not on PATH", map[string]string{"FAKE_NO_CLI": "1"}, 1, "claude is not on PATH"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runPresetsScript(t, merge(tt.env, "TEST_KEY", fakeKey), "doctor", "reported", "TEST_KEY")
			if r.code != tt.code || !strings.Contains(r.out, tt.want) {
				t.Fatalf("exit %d, want %d; output %q, want %q", r.code, tt.code, r.out, tt.want)
			}
			// The shim must pass the envelope on unchanged (#666 T1).
			if strings.Contains(r.log, "cli-stdout=mismatch") {
				t.Errorf("creep got other stdout than the CLI printed:\n%s", r.log)
			}
			if strings.Contains(r.out, "done") || strings.Contains(r.out, "sonnet") {
				t.Errorf("the envelope's text reached the output: %q", r.out)
			}
			for _, line := range strings.Split(r.log, "\n") {
				cli, ok := strings.CutPrefix(line, "cli=")
				if ok && !strings.Contains(cli, "/presets-live.") {
					t.Errorf("creep ran the CLI at %q, not the shim", cli)
				}
			}
		})
	}
}

// The shim passes the CLI's stdout and exit code on unchanged (#666 T1), so creep
// sees the CLI it would see without it.
func TestPresetsLiveShimKeepsExitCode(t *testing.T) {
	r := runPresetsScript(t, map[string]string{"TEST_KEY": fakeKey, "FAKE_ENVELOPE": "exit7"}, "doctor", "reported", "TEST_KEY")
	if r.code != 0 || strings.Count(r.log, "cli-exit=7") != 2 || strings.Count(r.log, "cli-stdout=match") != 2 {
		t.Fatalf("exit %d; the shim must pass exit 7 on for both calls:\n%s\n%s", r.code, r.out, r.log)
	}
}

// fakeCLI answers as claude -p or gemini with --output-format json, by
// the name it runs under: the envelope FAKE_ENVELOPE names, whose usage is
// the 120 input and 8 output tokens the fake egress.log charges unless the
// name says otherwise. claude: ok (usage and modelUsage, cache counts
// included), usageonly (no modelUsage), cc327 (Claude Code 2.1.327's
// shape: a main and a side model, cache writes broken down by lifetime),
// lifetimes (cc327 with the side model's lifetimes past its cache
// creation, though not past creation plus its 5 cache reads), lifetimefraction (cc327 with a lifetime count as a string), sidecall (a second model in
// modelUsage), newcounter (an input counter the reader does not know),
// fraction (a count that is not an integer), garbage (no JSON), exit7 (ok,
// then exit 7), mixed (220 and 9 on its first call, then usageonly: the
// reverse of the order mixed charges them). gemini: ok, nototal (no total),
// routing (a second model). Each envelope is also appended to FAKE_LOG.sent,
// so creep can check the stdout it got.
const fakeCLI = `#!/usr/bin/env bash
cat >/dev/null
calls="$(grep -c . "$FAKE_LOG.sent" 2>/dev/null || echo 0)"
claude_usage='"usage":{"input_tokens":20,"cache_creation_input_tokens":60,"cache_read_input_tokens":40,"output_tokens":8,"cache_creation":{"ephemeral_5m_input_tokens":60},"server_tool_use":{"web_search_requests":0}}'
sonnet='"claude-sonnet":{"inputTokens":20,"outputTokens":8,"thinkingTokens":3,"cacheReadInputTokens":40,"cacheCreationInputTokens":60,"cacheCreationEphemeral5mInputTokens":60,"cacheCreationEphemeral1hInputTokens":0,"webSearchRequests":0,"costUSD":0.0123,"contextWindow":200000}'
cc327_usage='"usage":{"input_tokens":10,"cache_creation_input_tokens":50,"cache_read_input_tokens":30,"output_tokens":6,"cache_creation":{"ephemeral_1h_input_tokens":0,"ephemeral_5m_input_tokens":50}}'
cc327_models='"claude-sonnet":{"inputTokens":10,"outputTokens":6,"thinkingTokens":2,"cacheReadInputTokens":30,"cacheCreationInputTokens":50,"cacheCreationEphemeral5mInputTokens":50,"cacheCreationEphemeral1hInputTokens":0},"claude-haiku":{"inputTokens":20,"outputTokens":2,"cacheReadInputTokens":0,"cacheCreationInputTokens":10,"cacheCreationEphemeral5mInputTokens":0,"cacheCreationEphemeral1hInputTokens":10}'
head='{"type":"result","subtype":"success","is_error":false,"result":"{\"done\":true}",'
flash='"gemini-3.5-flash-lite":{"tokens":{"prompt":90,"candidates":5,"total":128,"cached":50,"thoughts":3,"tool":10}}'
envelope() {
case "$(basename "$0"):${FAKE_ENVELOPE:-ok}" in
claude:ok | claude:exit7) echo "$head$claude_usage,\"modelUsage\":{$sonnet}}" ;;
claude:usageonly) echo "$head$claude_usage}" ;;
claude:cc327) echo "$head$cc327_usage,\"modelUsage\":{$cc327_models}}" ;;
claude:lifetimes)
  read5="${cc327_models/\"cacheReadInputTokens\":0/\"cacheReadInputTokens\":5}"
  echo "$head$cc327_usage,\"modelUsage\":{${read5/\"cacheCreationEphemeral1hInputTokens\":10/\"cacheCreationEphemeral1hInputTokens\":11}}}" ;;
claude:lifetimefraction) echo "$head$cc327_usage,\"modelUsage\":{${cc327_models/\"cacheCreationEphemeral1hInputTokens\":10/\"cacheCreationEphemeral1hInputTokens\":\"10\"}}}" ;;
claude:sidecall) echo "$head$claude_usage,\"modelUsage\":{$sonnet,\"claude-haiku\":{\"inputTokens\":300,\"outputTokens\":20}}}" ;;
claude:newcounter) echo "$head${claude_usage%\}},\"tool_input_tokens\":5}}" ;;
claude:fraction) echo "$head${claude_usage/\"output_tokens\":8/\"output_tokens\":8.5}}" ;;
claude:garbage) echo "not json" ;;
claude:mixed) if [ "$calls" = 0 ]; then echo "$head\"usage\":{\"input_tokens\":220,\"output_tokens\":9}}"; else echo "$head$claude_usage}"; fi ;;
gemini:ok) echo "{\"response\":\"{\\\"done\\\":true}\",\"stats\":{\"models\":{$flash}}}" ;;
gemini:nototal) echo '{"response":"x","stats":{"models":{"g":{"tokens":{"prompt":110,"candidates":8,"tool":10}}}}}' ;;
gemini:routing) echo "{\"response\":\"x\",\"stats\":{\"models\":{$flash,\"gemini-router\":{\"tokens\":{\"prompt\":40,\"candidates\":2,\"total\":42}}}}}" ;;
esac
}
out="$(envelope)"
printf '%s
' "$out" >>"$FAKE_LOG.sent"
printf '%s
' "$out"
[ "${FAKE_ENVELOPE:-}" != exit7 ] || exit 7
`

func merge(base map[string]string, k, v string) map[string]string {
	out := map[string]string{k: v}
	for bk, bv := range base {
		out[bk] = bv
	}
	return out
}
