// Command stubmodel is a deterministic stand-in model CLI that records the
// documentation site's GIFs with no model, key or network (#460).
//
// creep runs it as a command model (prompt on stdin, JSON on stdout) through
// the gateway, like any model CLI, so the GIFs show creep's real path: the
// tool canary, consent, calibration, discovery, the reader and egress.log.
// It answers each request creep sends from fixed rules, never from a model:
//
//   - the tool canary: it does nothing and replies {"done": true}, so the
//     canary passes because the stub has no tools;
//   - calibration: the tool probes by parsing the request, the context
//     probes by finding the assignment, and the pseudocode tasks by reading
//     the sink builtin and looking for a guard, a bound parameter, a type
//     allowlist or a literal template before it;
//   - discovery: route declarations and well-known sink calls by line;
//   - the reader: vulnerable when the sink line builds its argument by
//     concatenation or formatting, otherwise not vulnerable.
//
// It is not a model and its calibration tier says nothing about any real
// one. It reads stdin, writes stdout and opens nothing else; it is
// stdlib-only build tooling that the layers table (internal/tools/*) keeps
// out of the binary.
package main
