# ADR 0052: CONTRIBUTING.md is a short guide; releasing and model presets get their own policy pages

- **Status:** Accepted (2027-01-01, in advance: the maintainer approved the plan of #844 and accepted its ADR before this text existed. The coordinating session recorded it after the auditor and the tester had passed the text, and told the maintainer its main effect: a later edit of either page needs an ADR and the full agent loop)
- **Date:** 2027-01-01
- **Deciders:** @Ludocius
- **Amends:** [ADR 0018](0018-docs-only-exclusions.md) (the list of policy files only)
- **Fitness function:** the rows "Agent loop cannot erode" and "The docs-only shortcut covers only documentation (ADR 0018)" of [architecture.md §9](../architecture.md#9-fitness-functions) (`tools/prcheck:TestIsPolicyPath`, `TestADRProblems`, `TestDocsOnlyReason`, `TestDocsOnlyMatchesAgents`)

## Context

CONTRIBUTING.md held about 4,800 words: 1,900 on how a maintainer releases and 1,600 on model presets (#844). Someone with a first fix had to find the setup, the checks and the pull request steps among them. CONTRIBUTING.md is a policy file: a change needs an ADR and never takes the docs-only shortcut. Text moved to an ordinary page under `docs/` would lose both.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. Keep one file and add a table of contents | No link changes | A newcomer still opens 4,800 words |
| B. Move the two parts to pages under `docs/`, as ordinary documentation | Shortest change | The release rules could change with no ADR, on the auditor's review alone |
| C. Move them, and make the two pages policy files | Short guide, same protection | Two more paths in the guard and in AGENTS.md |
| D. Move them to the wiki | Nothing to guard here | No pull request, no review, no history beside the code |

## Decision

Option C. CONTRIBUTING.md keeps what a contributor needs: ways to help, setup, checks, the pull request, security-sensitive paths and the agent loop. `docs/releasing.md` holds the release steps, the release App and the repository rules. `docs/model-presets.md` holds the preset schema, the canary check and the live check.

Both pages are policy files by exact path (`policyPaths` in `internal/tools/prcheck`), are named in AGENTS.md, and have their own entry in `.github/CODEOWNERS`. What decided it: the rules stay as hard to change as before.

## Consequences

- No rule of the release, the presets or the agent loop changes. The phrases `make budget` pins stay in CONTRIBUTING.md.
- `make budget` pins no phrase of the new pages, as it pinned none of these sections before.
- CONTRIBUTING.md keeps the anchors `#releasing`, `#model-presets` and `#repository-rules`, so old links still land: the wiki links `#releasing`, and released binaries print "CONTRIBUTING.md, Model presets".
- Older ADRs that say "CONTRIBUTING.md, Releasing" or "Model presets" mean the new pages; their text stays as history.
- `prcheck` runs from the base commit, so the two pages are guarded from the first pull request after this one.
- A page that moves must take its entries along: `TestDocsOnlyMatchesAgents` fails when the file, its AGENTS.md mention or its CODEOWNERS entry is missing.
