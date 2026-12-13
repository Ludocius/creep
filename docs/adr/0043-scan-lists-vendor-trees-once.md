# ADR 0043: creep scan lists each proven vendor tree once

- **Status:** Accepted (maintainer, 2026-12-13)
- **Date:** 2026-12-13
- **Deciders:** @Ludocius
- **Amends:** [ADR 0039](0039-vendor-totals-and-vendortree.md) (the walk and its vendor totals) and [ADR 0009](0009-scan-and-why-contract.md) (JSON v1 gains the `not_evaluated` reason `vendor_tree`, SARIF a `creep/vendor-trees` note, additive).
- **Changes:** the report contract: one closed reason (`vendor_tree`), one text line, one Markdown and HTML line, one SARIF note. No flag, config key, dependency, exit code or network path.
- **Fitness function:** the rows "A planted git index never hides code behind exit 0" and "JSON report contract holds" of [architecture.md §9](../architecture.md#9-fitness-functions); `BenchmarkWalkInstalledTree` backs the walk's worst case.

## Context

#475 made `creep estimate` list each ignored, untracked tree once (`vendortree.Proofs.ProvenDir`, `walkOptions.treeOnce`) and print counts-only walk progress on a terminal (#472). `creep scan` kept ADR 0039's walk: every file of every installed tree listed `vendor`, with their bytes summed into `coverage.vendor_skipped`. On the #472 monorepo it lists about 130,000 `node_modules` files one by one and prints nothing while it walks; a field test on a 1.1k-file Kotlin backend listed 3,753 files of `build/` and `.gradle/` (#476). The walk's time and the report's size grow with what is installed, not with the code under review.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. Keep one `vendor` entry per file, walk faster | No contract change; bytes stay exact | Listing a file needs a directory read and a stat per file, so the walk still grows with installs; the report keeps every installed path |
| B. One entry per tree under the existing `vendor` reason | Walk bounded by what is outside installs | `vendor_skipped.files` would count directories as files and `bytes` would silently drop them; `ReadJSON` could not tell a tree from a file, so a planted report could count either way |
| C. One entry per tree under a new by-design reason `vendor_tree`, its files and bytes not counted, every format saying so | Walk bounded by what is outside installs; `vendor_skipped` keeps its exact meaning (files and bytes of `vendor` and `vendor_exceeds_read` entries) and `ReadJSON` still checks it against the list; additive under the ADR 0009 #26 rule, as `vendor_exceeds_read` was | A reader validating against an older copy of the schema with a strict enum rejects the new reason; the bytes of a tree are no longer stated |

## Decision

**C.** `creep scan` walks as `creep estimate` does (`scanWalkOptions`):

- **When.** A directory is listed once, as `vendor_tree`, and not entered only when `vendortree.Proofs.ProvenDir` holds (the repository's ignore patterns cover it, git tracks nothing at, under or above it, and no ignored directory above it decides it), the git index agrees with the working tree (`Proofs.Trusted`), and `report.ValidPath` accepts its name. Under an index that disagrees, with no index, past an ignore cap or past the scan deadline, every file is walked and listed as ADR 0039 says (`vendor`, `vendor_exceeds_read`, or read like first-party code), so the vendor bound (#380) and the fail-closed rewalk keep weighing each file.
- **Fail-closed rewalk.** Vendor that leaves discovery nothing to open is not believed whether it is listed per file or per tree (`hasVendor` counts both): the walk runs again with nothing proven and every file is read.
- **Report.** `vendor_tree` is left out by design, like `vendor`; its path names the directory. `coverage.vendor_skipped` keeps counting only `vendor` and `vendor_exceeds_read` entries and their bytes; a tree adds neither, and `report.New` refuses bytes when the only vendor entries are trees. Text, Markdown and HTML print `vendor trees: <n> directories listed once without being walked (ignored, untracked, under a git index that agrees with the working tree); their files and bytes are not counted`, SARIF a `creep/vendor-trees` note with the same text: counts only, never a path. `docs/schemas/report-v1.json` lists the reason.
- **Progress.** On a terminal, `creep scan` prints the same counts-only walk progress as estimate (`walkProgress`, threat model R13) on stderr; off one, nothing.
- **`--changed`.** A tree stays one `vendor_tree` entry: it is no longer listed as one `unchanged` entry per installed file.
- **Links.** A link into a tree listed once reaches nothing the walk recorded, so it is listed (`not_regular`, or `vendor` inside another proven tree) rather than covered, as in estimate since #472: fail closed. A link to the tree's own directory is covered.
- **Measured** (`BenchmarkWalkInstalledTree`, 50 tracked files beside an install of n files, an i7-10510U, Windows): the scan's walk took 11, 13 and 16 ms for n = 0, 2,000 and 20,000; the file-by-file walk took 15, 44 and 369 ms.

## Consequences

- R9's residual changes shape, not scope: code an archive hides behind a real or agreeing index is still listed by design, now as its top directory with a count of such trees rather than a byte total. A disagreeing index keeps the per-file bound (#380) and its totals. Threat model R8 and R13 point to the new row R32, which holds the tests.
- A JSON consumer that summed `vendor_skipped.bytes` to size installs sees only per-file vendor; trees are listed by path in `not_evaluated`.
- `creep reproduce` keeps the file-by-file walk: it only needs the paths it hands the sandbox, which are the same either way.
- Per-phase progress during calibration, discovery and the reader (the field test's 77 silent minutes) is out of scope here and is a follow-up.
