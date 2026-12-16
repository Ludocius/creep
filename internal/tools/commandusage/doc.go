// Command commandusage writes the billed tokens of the gemini preset's
// calls, numbers only, as internal/gateway/testdata/command_usage/gemini.csv,
// so the gateway's command-call charge can be checked against real bills
// (#560), as the claude-code sample of #488 is.
//
// The Gemini CLI reports no usage on stdout in text mode, but it records
// each session under its home. The gemini preset needs GEMINI_CLI_HOME in
// model.env, so a home kept for creep holds only creep's calls, one main
// session per call. The maintainer runs creep scans with the gemini preset,
// then `make command-usage-gemini`, which reads that home and writes one
// row per main session: the model, the bytes the call sent and received,
// the billed input (input, cached included, plus tool-use prompt tokens)
// and the billed output (output plus thoughts). The header names the CLI
// version (-cli) and the days the sessions started.
//
// The layout is the Gemini CLI 0.70.0 one, read from its bundle
// (chatRecordingService), not a contract, so the weekly live preset check
// (presets-live.yml) runs this tool on the sessions its gemini doctor run
// left, at the pinned CLI, and fails when they no longer parse (#681):
//   - a main session is chats/session-<time>-<id>.jsonl, one JSON record
//     per line: the metadata line, then message records ({"id","type",
//     "content", and for model turns "tokens" and "model"}) mixed with
//     {"$set"}, {"$patch"} and {"$rewindTo"} records. They are replayed as
//     createJsonlRecordAccumulator does: the last record per id, rewinds,
//     removeIds and content patches applied (orderIds is not: it changes
//     no count). A legacy chats/session-*.json, one metadata record with
//     every message, is read unless the CLI rewrote it as .jsonl.
//   - the first user turn is the CLI's own <session_context> block
//     (getInitialChatHistory); it is not what creep sent but is billed, so
//     it counts as overhead. The first other user turn is creep's prompt.
//   - a subagent's conversation is chats/<parent session id>/<id>.jsonl;
//     its bill is added to the parent's row. A subagent directory with no
//     parent session is an error, never a lost bill.
//
// The sample may undercount: side calls the CLI makes through its
// BaseLlmClient (checkNextSpeaker and similar), attempts it discards before
// recording tokens (InvalidStreamError retries) and turns a rewind removes
// are billed but not in the replayed session.
//
// A JSONL line that is not JSON is skipped as the CLI skips it; a JSON line
// of the wrong shape (a count as a string, a fraction, past int) is an
// error, since skipping it would drop its bill. encoding/json matches keys
// case-insensitively and the CLI does not; token counts are read by exact
// key, so a case variant there is ignored, while other fields (type,
// content, model) still match case variants.
//
// The tool reads local files only: it opens no network connection, starts
// no process and reads no key. It never prints what a session says, only
// counts, a model name reduced to [a-z0-9.-] and a day parsed as a time.
// It does not follow links, reads only regular files, refuses one larger
// than maxFileBytes, a JSONL line past maxLineBytes and token counts past
// maxTurnTokens, and stops past maxSessions files, so a planted tree cannot
// make it hang or leak content. A model turn whose tokens hold no input
// count is an error, so renamed fields never read as a zero bill.
package main
