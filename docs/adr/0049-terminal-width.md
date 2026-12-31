# ADR 0049: Ask the terminal its width with golang.org/x/sys

- **Status:** Accepted (2026-12-31, maintainer: "Añadir golang.org/x/sys", to Claude Code)
- **Date:** 2026-12-31
- **Deciders:** @Ludocius
- **Amends:** [ADR 0027](0027-mcp-server.md) (`golang.org/x/sys` is now a direct dependency, and creep links more of it than `cpu`)
- **Fitness function:** the rows "Only `gateway` reaches the network (invariant 1)" and "No dependency without an ADR (invariant 6)" of [architecture.md §9](../architecture.md#9-fitness-functions)

## Context

The progress trail of #809 needs 90 columns or more to show every phase; a narrower terminal gets the current phase only. The standard library cannot tell a terminal's width: the call needs `unsafe` or a system call by number, and `make budget` bans both. Shells do not export `COLUMNS`, so nearly everyone would get the short form on a wide window.

`golang.org/x/sys` wraps the call on each platform. It also wraps every other one, sockets and process starts included, which is why the budget banned the module.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. `COLUMNS`, else 80 | No dependency | Most users never see the full trail |
| B. `golang.org/x/sys`, held to one package | True width, follows a resize; the module is already in `go.sum` through the MCP SDK | A direct dependency; the raw-call guard needs an exact exception |
| C. `golang.org/x/term` | Smaller API | A new module, on top of `x/sys` |

## Decision

Option B. A new package, `internal/terminal`, is the only one that may import `golang.org/x/sys`. It reads the width (`TIOCGWINSZ`, `GetConsoleScreenBufferInfo`) and, on Windows, the console mode, which replaces a use of `syscall` in `internal/cli`. The same calls tell a real terminal from the null device, which the standard library's file mode does not. It changes nothing on the terminal.

The width comes from the terminal, then `COLUMNS`, then 80. It is read again at each redraw, at most 10 times a second, so a resize is followed with no signal handler.

The guard stays exact:

- `syscallAllowed` (`internal/tools/budget/imports.go`) names the two files that may import the module, one package of it each (`TestNetImportFailsBudget`).
- `sdkAllowed` (`internal/tools/linkcheck/uses.go`), the list that already holds the MCP SDK to its names, lists the few functions, types and constants they may use of it. Any other name, such as a socket, a raw call or a library loaded by name, fails, as does a dot import (`TestSDKUsesAllowlisted`).
- `linkProven` lifts the process reach check for `internal/terminal` alone (`TestProcessReachExemptXsysOnlyForTerminal`), and `linkcheck` still fails when a release binary links one of the module's socket or process functions, whoever calls it.

## Consequences

- License: BSD-3-Clause. Version v0.44.0, the one the MCP SDK already brought in; its notice already ships. It adds no module to the graph.
- A new use of `x/sys` needs a new name in `sdkAllowed`, and in another file a new entry in `syscallAllowed`.
- A window made narrower than the line on screen can leave a piece of the old line above, because some terminals wrap it again themselves. The next lines are right. Pressing Enter during a scan leaves the old line in the same way.
