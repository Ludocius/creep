// Package models speaks the model contracts: OpenAI-compatible chat
// completions (OpenAI, Ollama, vLLM, LM Studio, Groq, OpenRouter), the
// Anthropic messages API and model CLIs (prompt on stdin, JSON on stdout),
// with no provider SDK.
//
// It exists so that the rest of creep asks for "a JSON object of this shape"
// and gets back a closed Go struct, while every wire detail stays here:
//   - It never opens a connection. Every request is a gateway.Call sent
//     through a SendFunc, in production Through(egressLog, client), so
//     consent, the token budget, egress.log and the allowlisted dialer apply
//     (AGENTS.md invariants 1 and 2). The package cannot import net or
//     net/http; `make budget` enforces it.
//   - Each Call reserves the payload's byte count plus the request's output
//     cap, and that same cap is the request's max_tokens. A byte-level
//     tokenizer makes no more tokens than bytes, so this bounds the tokens of
//     what creep sends, but not provider-side overhead: an Anthropic forced
//     tool call adds about 350 input tokens, so a small call can report more
//     than it reserved. The gateway charges the reported usage after the
//     reply and refuses the next reservation, so a run can end at most that
//     overhead times the calls in flight past budget.max_tokens (#157).
//   - The API key comes only from CREEP_API_KEY (KeyFromEnv). It travels in
//     Call.Header, which the gateway never logs; Key never prints its value,
//     and no error quotes it or the endpoint.
//   - Model output is untrusted data (invariant 4). It is decoded into the
//     caller's closed struct with unknown fields refused, after a size cap,
//     and never executed. A second token pass (strictkeys.go) refuses
//     duplicate keys and keys that differ from a json tag only in case, at
//     any depth, which encoding/json would otherwise accept, and every
//     reply holding an object of a type that gives one JSON name to two
//     fields (promoted from embedded structs), whose precedence it does
//     not copy. A reply that
//     does not parse, is cut off, is a refusal or fails the struct's
//     Validate is retried at most Retries times, each retry carrying the
//     reason as context; then Complete returns an *InvalidOutputError. The
//     reason is creep's fixed text, which never includes a key or value from
//     the reply, except a caller's Validate message, which is cut to 256
//     bytes of printable ASCII.
//   - Structured output uses what the endpoint supports: JSON schema, a GBNF
//     grammar (llama.cpp servers), a forced tool call, or the prompt alone.
//     Anthropic supports tools and prompt.
//
// The command contract (Contract "command") runs a model CLI instead:
// prompt and schema as plain text on stdin, the JSON object alone on
// stdout, decoded exactly like an HTTP reply. Its SendFunc is
// ThroughCommand, so the gateway's consent, budget, egress.log and process
// limits apply (ADR 0014). It takes no API key. Canary sends a trap prompt
// (create a file, run a command) once per command per run and returns a
// *ToolsEnabledError, naming the flag to fix for known CLIs, when the CLI
// acted on it. A CLI with a JSON envelope that answers it with an error of
// its own, or outside the envelope, fails too: the model may not have seen
// it. Any other answer passes, an empty one included, so a bare-text CLI
// that prints an error and exits 0 does as well. A CLI that leaves files on
// any later call fails that call.
//
// A call that failed is not the model's fault, so Complete returns it at
// once unless the client was made with RetryFailures (the scan's discovery
// and reader, #825). Then a failure that may pass (a CLI that exited
// non-zero, timed out or reported an error in its envelope, a connection that failed or stalled, HTTP 429 or
// 5xx) is sent again after a short wait, a fixed number of times per
// Complete, each try a whole gateway call; the wait ends with the context.
// Consent and budget refusals, the allowlist, a tool-use violation, every
// other status and any other malformed envelope are never sent again.
// Options.Readable lets a cache keep no reply that would fail so.
//
// Options.Rejected is told why each invalid reply was rejected (Rejection),
// so a model that refuses is not taken for one that cannot write JSON
// (#827). A command model has no refusal mark, so a reply with no JSON
// object in it is RejectedProse; no phrase is matched.
package models
