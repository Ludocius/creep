# ADR 0050: Read the secret rules files in their own package

- **Status:** Accepted (maintainer, 2027-01-01, in the coordinating Claude Code session, after hearing that it works like raising the cap by about 229 lines; recorded by Claude Code)
- **Date:** 2027-01-01
- **Deciders:** @Ludocius
- **Fitness function:** the rows "Layer table holds" and "Large packages stay visible" of [architecture.md §9](../architecture.md#9-fitness-functions)

## Context

`internal/redact` is capped at 3600 code lines ([architecture.md §6](../architecture.md#6-maintainability-matrix)). #830 took it to 3582, so the next redaction fix may not fit (#833). The package decides what never leaves the machine, so making room must not change what it masks.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. Simplify in place | No new package | `dupl`, `unused` and `unparam` find 7 lines only tests use and one unused parameter; more means merging detectors that differ on purpose |
| B. Move the rules-file reader (`toml.go`) | 229 lines; one function in, plain data out; it runs once per process and never reads scanned text | One more package |
| C. Move the private-key detector (`pem*.go`) | 296 lines | It shares `span`, labels and letter helpers with the other detectors, so these would be exported or copied |
| D. Raise the cap | No code change | The package keeps growing |

## Decision

Option B. `internal/redact/rulefile`, in layer 0, reads the gitleaks-format files and returns their rules; `internal/redact` alone may import it. `redact` keeps the embedded files, their pinned hash, the compilation and every detector. B is the only option that leaves each line that reads scanned text as it was.

## Consequences

- `redact` holds 3353 of 3600 code lines. The cap stays, but it used to include the reader: the two packages together may now grow about 229 lines more than before, and `rulefile` (231 lines) has no cap row of its own.
- The reader keeps its tests, moved with it, and its path stays under the `/internal/redact/` entry of CODEOWNERS.
- A rules-file syntax change is made in `rulefile`; a new secret form still extends the grammar in `redact`.
