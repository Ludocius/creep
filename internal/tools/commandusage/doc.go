// Command commandusage writes the billed tokens of the gemini preset's
// calls, numbers only, as internal/gateway/testdata/command_usage/gemini.csv,
// so the gateway's command-call charge can be checked against real bills
// (#560), as the claude-code sample of #488 is.
//
// The Gemini CLI reports no usage on stdout in text mode, but it records
// each session under its home, $GEMINI_CLI_HOME/.gemini/tmp/<project>/chats/
// session-*.json, with the tokens of every model turn (input, output,
// cached, thoughts, tool). The gemini preset needs GEMINI_CLI_HOME in
// model.env, so a home kept for creep holds only creep's calls, one session
// per call. The maintainer runs creep scans with the gemini preset, then
// `make command-usage-gemini`, which reads that home and writes one row per
// session: the model, the bytes the call sent (the first user turn) and
// received (the model turns' text), the billed input (input, cached
// included, plus tool-use prompt tokens) and the billed output (output plus
// thoughts).
//
// The tool reads local files only: it opens no network connection, starts
// no process and reads no key. It never prints what a session says, only
// counts and a model name reduced to [a-z0-9.-]. It does not follow links,
// reads only regular files, skips one larger than maxFileBytes and stops
// past maxSessions sessions, so a planted tree cannot make it hang or leak
// content. The session layout is the Gemini CLI's own, not a contract: a
// session it cannot parse is an error, never a silent zero.
package main
