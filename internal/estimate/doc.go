// Package estimate is the cost model behind `creep estimate`: what the
// requests a scan would send add up to, the least budget that completes the
// scan, and the advice that names it (ADR 0011). It also backs the hint a
// scan prints when it stops for its budget (#473): the budget keys, Limits
// and the creep.yaml note come from here, so both commands name a budget
// key the same way.
//
// It exists so the CLI only wires the estimate: the CLI walks the
// repository, runs discovery, the planner and the slicer as the scan would,
// and hands every request to a Meter, which measures it and never sends it.
// Everything here is arithmetic over those measures and the configured
// budget:
//
//   - Measure counts calls, cached calls, request bytes, the tokens the
//     gateway settles them to and the largest reservation gap, by the
//     gateway's own pricing (gateway.CallTokens, gateway.ReservedTokens).
//   - Meter is a send function with no transport: it holds no client,
//     dialer or gateway link (invariants 1, 2 and 5), answers from a cache
//     lookup or a canned reply, and fails every other request with
//     ErrNoModelCall.
//   - RoomFor owns the room rule: it replans with no token limit only when
//     the budget left sinks out. Room, Fit and the advice turn a tier's
//     plan and measures into the least budget.max_calls, budget.max_tokens
//     and budget.max_seconds that fit, and the text that names them. The
//     advice prints counts and key names only, never repository text.
//
// It reads no file, starts no process and opens no connection.
package estimate
