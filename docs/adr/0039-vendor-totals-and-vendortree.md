# ADR 0039: Vendor totals in every report, and the vendor proof in its own package

- **Status:** Proposed
- **Date:** 2026-11-29
- **Deciders:** @Ludocius
- **Amends:** [ADR 0009](0009-scan-and-why-contract.md) (JSON v1 gains `coverage.vendor_skipped`, SARIF a `creep/vendor-skipped` note, additive), [ADR 0017](0017-language-agnostic-analysis.md) (step C kept `vendorproof.go` and `trackedtree.go` in `cli`; they move out).
- **Changes:** the report contract (one optional JSON field, one text line, one Markdown line, one SARIF note); the layer table (§3 of [architecture.md](../architecture.md)); caps on the ignore patterns per walk (2,048 patterns, 8,192 pattern names, 64 KiB of pattern names, 1 KiB of wildcard names, no name over 256 bytes). No flag, config key, dependency, exit code or network path.
- **Fitness function:** the rows "A planted git index never hides code behind exit 0" and "Scan never reads as clean when coverage is partial" of [architecture.md §9](../architecture.md#9-fitness-functions); `manual: auditor` for the layer move.

## Context

The v0.6 release review found three things about the vendor rule (#366, #380):

1. **Pentest, Low.** A handed-over archive can carry a real but partial `.git/index` (one git wrote, then an untracked `evil/` added) beside a pattern that ignores it. The index agrees with the working tree, so `evil/` is listed `vendor`, unread, and the run can exit 0 (threat model R9). The maintainer decided earlier to trust only what real git wrote, so the vendor decision stays. What the reports lack is how much the rule left unread: the by-design summary counts vendor files, but no format says how many bytes they hold.
2. **Architecture, Medium.** The proof (`vendorproof.go`, `indexcheck.go`, `trackedtree.go`) and the vendor bound (`vendorbound.go`) sat in `internal/cli`, the only layer-7 package, which architecture §5 marks **Watch**.
3. **Architecture, Medium.** Each file is matched against the patterns of every `.gitignore` above it, each file up to 256 KiB: cost files x depth x patterns, with no bound on the patterns in all.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. Reread trees behind a partial index | Closes the pentest finding | Reverses the maintainer's decision; a real checkout with untracked installs would send them to the model |
| B. Totals in every format, JSON additive | The operator sees how much the rule left unread; v1 consumers that do not know the field ignore it (additive rule of the ADR 0009 #26 amendment) | The archive can still hide code; the totals only say how much |
| C. Totals in text, Markdown and SARIF only | No contract change | JSON consumers (CI gates, `creep why`) cannot read it |

For the cap: none (today), a cap per file, or a cap per walk. Only a cap per walk bounds files x patterns. A cap on patterns alone does not bound the cost (tester review): one anchored pattern of about 52,000 names (`/**/x/**/x/...`) fits in one 256 KiB file under 2,048 patterns and cost 56 ms per file, so the names and their bytes are capped too. Bytes alone do not bound it either (auditor review): `path.Match` rescans a wildcard name, a bracket class whole, at every position of the path name, so one unanchored `*[b-bb-b...]` of about 64 KiB cost 37 ms per file against 200-byte names; wildcard names get their own small cap, and no name may exceed 256 bytes.

## Decision

**B**, with a cap per walk and the package move:

- **Report.** `coverage.vendor_skipped` (`files`, `bytes`) is written when any file is listed `vendor` or `vendor_exceeds_read`. `files` is counted from `not_evaluated`, `bytes` is the walk's sum of the regular files' sizes (a link counts as a file of no bytes). `report.New` refuses negative bytes or bytes with no vendor file, and `report.ReadJSON` refuses totals that disagree with the report's own list, so a planted report cannot claim less. Text prints `vendor: <n> files, <b> bytes listed without being read (ignored, untracked trees)`, Markdown the same line under the class table, SARIF a `creep/vendor-skipped` note. A v1 report written before this ADR has none and still reads.
- **Package.** `internal/vendortree` (layer 5, imports `discover`, `redact`, `gitindex`, `repofile`) exports `Proofs` (`New`, `None`, `Proven`, `Trusted`, `Overflowed`), `Weight` (`Add`, `Exceeded`, `VendorBytes`) and the `Tree` it reads through. It opens nothing: `cli` hands it a `Tree` whose reads are confined to the scan root, never block on a FIFO and recover an `os.Root` panic. `cli` keeps the walk and `boundVendor`, which relabels gaps. Behavior is unchanged.
- **Caps.** One walk loads, over every ignore file, at most `vendortree.MaxIgnoreRules` (2,048) patterns, `MaxIgnoreSegments` (8,192) pattern names (the `/`-separated parts, a run of `**` counting once), `MaxIgnorePatternBytes` (64 KiB) of those names, `MaxIgnoreWildcardBytes` (1 KiB) of names holding `*`, `?` or `[` (`**` not among them), and no name over `MaxIgnoreNameBytes` (256 bytes). Past any cap nothing is proven and the walk runs again with no vendor proven, so every file is read (fail safe). A pattern costs its names x (path depth + 1) name matches; a literal name stops at its first differing byte, a wildcard name costs its bytes x the path name's bytes. Measured with patterns built to be slow (`BenchmarkWalkMaxIgnore`, 2,000 files three deep, and `BenchmarkWalkLongNames`, 200 files with 255-byte names, on an i7-10510U), per file: 0.74 ms at the pattern cap, 0.40 ms at the name cap, 0.89 ms at the byte cap, 0.05 ms at the wildcard cap with short names and 0.79 ms with 255-byte names against bracket classes, anchored or not. Wildcard cost grows with the path's bytes, about 0.8 ms per 255-byte name in the path; the scan deadline bounds the walk.

## Consequences

- The residual of R9 stays: an archive can still hide code as `vendor` behind a real or agreeing index; the totals make its size visible. Threat model R9 and R12 say so.
- A repository past any cap in the files the walk reads (real ones hold tens to a few hundred short patterns) gets no vendor trees, so its installs are read and cost more tokens. The scan deadline still bounds the walk.
- `make protections` runs `TestProofsCapIgnoreRules`, `TestProofsCapIgnoreSegmentsAndBytes`, `TestWalkPastIgnoreCapReadsEverything`, `TestVendorSkippedInEveryFormat` and `TestReadJSONRefusesForgedVendorTotals`; `docs/schemas/report-v1.json` describes the field.
