// Package reader asks the model whether one hypothesis holds in a slice of
// redacted code, and turns the answer into a verdict the planner can use.
//
// It exists because the reader is the only step that shows repository text
// to a model, so it is the step a prompt injection in that text can fool.
// The package is built so that a fooled reader has nowhere to write
// instructions (docs/architecture.md §3: planner and reader never import
// each other):
//
//   - Prompts are versioned data (prompts.go): one system prompt per tier,
//     embedded from prompts/{s,m,l}.txt and named by PromptVersion. Each has
//     a token budget that covers the prompt and the output schema sent with
//     it; prompts_test.go fails when a prompt grows past it. Tokens are
//     counted as bytes, the same upper bound models reserves per call.
//
//   - The model's reply decodes into Answer, a closed struct (output.go):
//     models.Complete refuses unknown, duplicate and case-variant keys,
//     prose around the JSON object and wrong types, then Answer.Validate
//     allows only a verdict from the enum, at most MaxEvidence ascending,
//     non-overlapping line ranges and an integer confidence from 0 to 100.
//     Schema and Grammar send the same shape to endpoints that can
//     constrain output.
//
//   - Project (signal.go) checks the ranges against the lines the model was
//     shown and returns a Signal: hypothesis ID, verdict enum, confidence
//     and line numbers. Both ends of a range must be shown lines; a range
//     across lines the slice skipped is cut to its shown lines (#480), and
//     more than MaxEvidence ranges after the cut is refused. Signal is the only reader output the planner may
//     receive, and signal_test.go fails if a string, byte slice, map,
//     interface or any other type that can carry text becomes reachable
//     from it, so free text from the model can never reach planner input.
//
//   - Slicer.Build (slice.go) builds the user turn for each route→sink
//     hypothesis from redact.File output only: each file is redacted whole
//     before a line is picked. The raw content is used only to check that
//     redaction kept every line in place, and to find the line number of a
//     signature a second time: it is used only when the redacted lines give
//     the same one (signatures). No raw text leaves either check. The slice holds the sink
//     line, the handler's def, decorators and def continuation, the def
//     around the sink, then the assignments and guards that reach the sink
//     (flow.go: a backward walk by names and Python indentation, each walk
//     capped at maxScanBytes). A sink line or a non-def handler line that
//     leaves a bracket open also gets the lines that close it, at most
//     maxHeaderLines: the arguments of a multi-line call and the parameters
//     of a Kotlin, Java or Go handler (#480). A guard also counts when it
//     tests a name assigned in one target list with a tracked one, as
//     `if !ok {` after Go's `v, ok := allowed[k]`, or ends with Ruby's
//     `unless`, so the check that rejects the input is shown (#581); at
//     most maxHeldGuards guards wait for such a pairing. Lines are numbered as in the
//     file and Shown lists them, so Project refuses citations of lines not
//     shown.
//
//   - Each tier caps the user turn (sliceBudget in render.go; prompts_test.go
//     holds system prompt, schema and slice under one budget). A slice over
//     it keeps its most important lines, cuts long lines, ends with a note
//     and is marked Partial; it is never dropped. A file Read or redact.File
//     rejects is listed as not scanned and its hypotheses as not evaluated;
//     redact.ErrRunFull stops the run and marks it incomplete. Every
//     repository line sits behind its line number in the user turn, and
//     escape.go first turns every control and format rune and every line
//     or paragraph separator (CR, FF, VT, NEL, U+2028, U+2029, ESC, bidi
//     controls) and every non-UTF-8 byte into a visible escape, so no
//     repository line can render as a fake code line or HYPOTHESIS header.
//     Prompt-injection text stays data and never reaches the system prompt.
//
// The user turn is a "HYPOTHESIS: <class>, source line N, sink line M"
// line built from enums and integers only, a "CODE:" line, the slice's
// escaped lines as "N| text" in file order, and "[slice truncated: ...]"
// when lines were left out or cut. Budgets per tier: S 2048, M 4096, L 8192
// bytes, a hard cap measured after escaping; a line is cut at budget/8.
//
// A Target from a recipe (internal/recipe, ADR 0025) may carry a Hint,
// untrusted text like the code: Build refuses one over MaxHintBytes or
// MaxHintLines, redacts it with redact.File, escapes it like a repository
// line and shows it between the HYPOTHESIS line and CODE as a "HINT (...)"
// header and "~ " lines, cut to budget/4 bytes. Evaluate then adds
// prompts/hint.txt to the system prompt: the hint is data,
// and evidence cites CODE lines only. A target without a hint gets exactly
// the user turn and prompt above, so no recording changes.
//
// A Target from a file where creep saw no request handler (NoRequest, ADR
// 0051) makes Evaluate add the tier's prompts/norequest_*.txt, which says
// who the attacker is in a library or a command-line tool. A Target with no
// entry point (NoEntry) takes the function around its sink as the source:
// signatureLine (signature.go) finds it in code with comments and strings
// blanked (codemask.go), for the languages it knows, and refuses when in
// doubt; its comment lists the known misses. Any other target is cut as
// before.
//
// Hypotheses that get no slice are listed in SliceReport.NotEvaluated with
// a closed SkipReason: file_not_scanned (the file is in NotScanned with its
// gateway.SkipReason), run_full, line_out_of_range (past the file's end or
// MaxLine), hint_refused (the hint is over its limits or redact.File
// refused it) and lines_shifted (redaction joined lines, as a multi-line
// private key does, so the file's numbers would not match; the file is
// also in NotScanned with FileLinesShifted).
//
// Known limits: the flow walk reads Python, by names and indentation, and
// other languages only as far as they look like it; it follows names
// within one file and the function around the sink, not into helpers in other files or across calls; a guard contributes only
// its first body line; and it over-approximates, since an assignment never
// stops a name from being tracked. Three more, none of which can leak a
// secret or forge a line (#197):
//   - lines_shifted holds because redact.File never adds a newline (pinned
//     by redact's TestFileNeverAddsNewlines), so equal "\n" counts mean no
//     line moved.
//   - Slice.Redactions counts the markers in the text sent, so a marker
//     that a line cut splits is not counted, and the counts in egress.log
//     can be slightly low.
//   - Backslashes are not escaped, so a literal `\x0d` in the source reads
//     the same as an escaped CR; the text stays visible on its own line.
//     Escaping runs before the flow walk, so a leading form feed, which
//     Python reads as an indentation reset, becomes `\x0c` and that line
//     reads as indent 0: the def around the sink can then be the wrong
//     block without the slice being marked Partial (accuracy only).
//
// Evaluate (evaluate.go) asks the model about one slice: the tier's system
// prompt, Slice.Text as the user turn and Slice.Redactions for egress.log,
// sent with models.Complete through the caller's client (the gateway in
// production), then Project. A slice records the tier Slicer.Build cut it
// for, and Evaluate refuses it under any other tier's prompt (ErrTier). Any
// answer that fails the schema, Validate or Project is an error, never a
// verdict.
//
// Replay fixtures (#95, #204): testdata/replay/<tier>/<app>/cache holds one
// recorded reply per hypothesis on each recorded testdata/apps app for each
// of the tiers S, M and L, in the internal/state cache format, keyed by the
// SHA-256 of the exact request body. The first four apps are there; the
// corpus's other languages are in testdata/replay/corpus/<tier>/<app>,
// recorded live under their own headers and never synthesized (#782).
// replay_test.go runs every app's vulnerable and safe variants at every
// tier through Slicer.Build and Evaluate from those
// recordings, with no network and no key, and checks the verdicts
// expected.json implies: vulnerable citing the sink line on the vulnerable
// variant, not_vulnerable on the safe twin, for a tier whose replies are
// synthesized from expected.json: that pins the reader path (slicing,
// prompt, request, decoding, projection), not a model's judgement. Every
// committed tier is live (#356, #385, ADR 0038 and its amendment): its
// provenance.json names the model, how it was reached and the date, and
// holds the outcome each reply gave, and the replay must give exactly
// those, right or wrong. Tier S comes from the pinned Ollama model, and
// only .github/workflows/live-record.yml re-records it (gatewaytest.Live,
// with CREEP_LIVE_ENDPOINT and CREEP_LIVE_MODEL set). Tiers M and L come
// from a maintainer's Claude Code CLI through the claude-code preset, a
// model whose calibration lands at that tier (gatewaytest.LiveCommand, with
// CREEP_LIVE_PRESET and CREEP_LIVE_TIER set). -update never rewrites a
// live tier. `creep scan --record` (#8)
// cannot produce these files: it records into the user's run-state store
// under the user's secret, keyed on the endpoint and request body, the
// configured model and a reader.rN.cN label, while the fixtures key on
// the body and model alone and reader.vN. They are signed with a fixed
// public test secret, so a real run, which uses the user's own secret,
// never serves them. A
// missing, torn, edited, foreign or stale recording fails the test
// (replay_fail_test.go). testdata/slicing holds reader-only cases, code
// shapes testdata/apps lacks and nothing builds or runs, as the Kotlin
// Spring handler and multi-line RestTemplate.exchange call of #480 (#505):
// they are recorded live at M and L only, under their own headers in
// testdata/slicing/replay, by TestSlicingReplay. testdata/norequest holds
// three pairs with no request handler (#843), recorded by
// TestNoRequestReplay at S too, from a local Ollama model on a maintainer's
// machine and not by the workflow (ADR 0051). After changing a prompt,
// the schema, slicing or an app, dispatch live-record.yml and re-record M
// and L (ADR 0038 amendment), with -run TestSlicingReplay and
// TestNoRequestReplay as well:
//
//	CREEP_LIVE_PRESET=claude-code CREEP_LIVE_MODEL=<model> \
//	CREEP_LIVE_COMMAND_ENV=ANTHROPIC_MODEL ANTHROPIC_MODEL=<model> \
//	CREEP_LIVE_BASE_MODEL=<model> CREEP_LIVE_CLIENT="claude-code preset, Claude Code <version>" \
//	CREEP_LIVE_TIER=M go test ./internal/reader -timeout 90m -run TestAppsReplay -update
//
// -run '^TestAppsReplay$/^[SML]$' records the first four apps alone, and
// '^TestAppsReplay$/^corpus$' the others alone.
package reader
