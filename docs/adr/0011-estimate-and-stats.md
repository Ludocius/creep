# ADR 0011: `creep estimate`, `--stats` and prices

- **Status:** Accepted (maintainer approval on PR #219, 2026-11-16)
- **Date:** 2026-11-16
- **Deciders:** @Ludocius
- **Changes:** the CLI contract: a new command `estimate` and the global flags `--stats`, `--price-in` and `--price-out`
- **Amended by:** [ADR 0024](0024-discovery-stability.md) (`estimate --stability N` meters every sample)

## Context

#15 asks for the cost and time of a scan before it runs (tokens and calls for subscriptions, money for APIs) and for what a run spent afterwards (time per phase, cache hit rate, tokens, cost). ADR 0009 fixed the `scan` and `why` contract and does not cover either. Constraints:

- `estimate` must make no network call and no model call (invariants 1, 2 and 5). Only `internal/gateway` may open a connection.
- Output must never carry repository text unescaped.
- Acceptance: within ±30% of what a scan spends on the testdata apps.

## Options

| Option | Pros | Cons |
|---|---|---|
| A. Upper bounds only: `reader.CallTokens(tier)` per planned hypothesis | Trivial | Several times the real spend (the slice budget is a cap, not a size); fails ±30% |
| B. Build the scan's own requests (static graph → planner → slicer → `reader.Evaluate`) and hand them to a send function with no transport that measures and refuses them | Exact request bodies, exact cache keys (calls already in `.creep/cache` are known), exact gateway reservations; reuses the scan's code paths | Runs redaction and slicing locally (seconds on large repos); token count still needs a bytes-per-token ratio |
| C. A token counter per provider tokenizer | Exact tokens | A dependency per tokenizer (ADR each), and none exists for local models |
| D. A built-in price table | Cost without flags | Prices change often; a stale table is wrong without saying so |

## Decision

Option B, prices from flags only (not D), and this contract. What decided it: the scan's own request bodies are the most accurate input there is without a tokenizer, and measuring them needs no new code path that could reach the network.

**`creep estimate [.]`** estimates a scan of the current directory. It reads the config like `scan`, but needs no API key and accepts any `model.contract`; it never creates `.creep`. It walks the repository with the static extractor, then for each tier S, M and L plans with the scan's budget and builds every slice. Each request goes through `models.HTTP` with the scan's options and a send function that has no client, dialer or gateway link: it records the body length, the gateway reservation and whether `.creep/cache` holds the reply, and returns an error. The calibration cache is checked through the same path with a model that cannot send; on a miss, calibration is measured once against a canned unparseable reply and reported as a lower bound (larger context probes follow only if the model passes the first), and its calls are added to every tier. It prints text only (`--format` other than text exits 2); the numbers are counts, tier names and reason IDs, never paths. Tokens are request bytes / 4.5 plus 40 output tokens per uncached call; time is uncached calls × 5 s, since the scan makes one call at a time. It warns when the gateway's reservations would pass `budget.max_tokens` or the uncached calls `budget.max_calls`, lists sinks the plan leaves out by reason, and predicts the incomplete reason the scan would end with. It exits 0, or 2 for usage and configuration errors. Since #260, `budget.max_seconds` bounds the estimate as it bounds a scan (ADR 0009 amendment): past it the estimate reads nothing more, counts what it did not reach as `budget`, prints `PARTIAL ESTIMATE` and exits 4, so a crafted repository cannot hold it for minutes nor make a cut estimate read as whole.

**`--stats`** (scan) prints, after the result, the time of each phase (`calibrate`, `static`, `plan`, `read`, `report`), model requests (sent, served from the run-state cache, failed, hit rate), requests by purpose, tokens in and out as the provider reported them for sent calls, tokens the cached replies report, and the cost. It goes to stdout with `--format text` and to stderr otherwise, so a JSON, SARIF or Markdown report on stdout stays valid. The counters wrap the send function on both sides of the cache, so they hold only numbers and the pipeline's own purpose labels.

**`--price-in`, `--price-out`** are prices per 1M tokens, 0 to 10^6, in whatever currency the user reads them in; NaN, Inf and negative values exit 2. With neither set, no cost is printed. With `model.contract: command` no cost is printed: a subscription CLI spends quota, so calls and tokens are the measure.

Like every flag, the three are global (`flag`, no framework); commands that do not use them ignore them.

## Consequences

- `estimate` reuses `planSinks`, `targetsFor`, `incompleteReason` and the new `modelOptions`, so a change to the scan's model options or plan changes the estimate with it. `TestEstimateSourceHasNoTransport` fails if an estimate source names a transport; `TestEstimateMakesNoModelCalls` fails if estimate asks for one or hands calibration a model that can send.
- `TestEstimateWithin30Percent` compares the estimate with a recorded scan on each testdata app, with a fake model that reports usage as a tokenizer pre-tokenizer would. Real tokenizers count at least that many tokens, so the ratio (4.5 bytes per token) may need a change once real runs are measured; it is one constant.
- Stats are kept in memory, not in the run state: the JSONL run state (#8) records step IDs for resume, and timings are not needed to resume.
- The calibration lower bound leaves out the larger context probes (up to about 160 KiB of input) for models that pass the first.

## Amendment (#222, 2026-11-21)

This amendment corrects the record without rewriting it. The decision above stays as accepted on 2026-11-16, and these points override it where they differ:

- **What `estimate` writes.** "It never creates `.creep`" stays true, but it is not the whole story. `estimate` writes nothing in the repository except one case: when `.creep` already exists, opening its cache adds creep's own `.creep/.gitignore` if that file is missing. Like `scan`, it may create creep's user-level files: the state key (`<user config>/creep/state.key`) and the calibration cache directory (`<user cache>/creep`).
- **No static extractor.** ADR 0017 (#265) removed the static extractor. `estimate` now walks the repository for the inventory, runs the lexical tripwire and measures the discovery requests and every reader slice. It no longer runs the static graph. Where option B above says "static graph → planner → slicer", read "inventory and discovery → tripwire → planner → slicer". The `--stats` phases are `walk`, `calibrate`, `discover`, `plan`, `read` and `report`, not `static`.
- **Failed requests.** The gateway and the run-state cache return a 429 or 500 reply with no Go error. `--stats` now counts any reply other than 200, and any transport error, as failed. Before, such a reply counted as sent with no token count.
- **Stats on failure.** With `--stats`, a scan that fails after opening its session (exit 2 or 3: the walk, the tool canary, calibration, the analysis, building the report) prints the stats block on stderr after the error. A run that spent tokens and then failed is the one where the cost matters most.
- **Known bias of the token ratio.** No real provider run has been measured yet. The 4.5 bytes per token ratio and `TestEstimateWithin30Percent` are checked only against a fake model that reports a cl100k pre-token count. Real BPE tokenizers count at least that many tokens, so the estimate's current 11–20% overestimate may shrink, or become an underestimate, on real providers. Treat the token and cost figures as accurate to about ±30% against pre-token counts, not against a provider's bill. When real runs are measured, `gateway.BytesPerTenTokens` is the one constant to change (estimate and the command-model charge shared it from #483 until #488, below).

## Amendment: `--stability` (#37, ADR 0024)

`creep estimate --stability N` builds and meters every discovery batch and reader request once per sample, each with the sample's own `-s<k>` label, so the cache lookup is the one the scan makes; the calls, cached calls, tokens, time and the budget warnings count every sample, and the output says `stability: N runs`. Without the flag nothing changes.

## Amendment: unreadable paths (#463)

`creep estimate` also prints `PARTIAL ESTIMATE` and exits 4 (ADR 0007) when any path is listed `read_failed`: a directory the walk may not read or a file discovery cannot read, as the scan would end incomplete. It prints the count only, never the paths.

## Amendment: the scan's own model and cache (#478)

A field run showed the estimate measured a different model than the scan: a `command` model as `openai`, and every model with no retries, so no request body and no calibration key matched the scan's and nothing was found cached. `estimate` now measures with the scan's own client options (contract, endpoint, name, retries); a `command` model is measured at the endpoint of its gateway command, which is resolved and never started, and answered in its own wire format. The calibration lookup is cache only. A request whose reply `.creep/cache` holds is served that recording, as the scan's default mode would serve it, so the sinks the model proposed in a cached discovery batch and the retries of a cached invalid reply are counted; with every reply cached, the estimate matches a replayed scan call for call (`TestEstimateMatchesReplayedScan`). The recording goes through the same decoders as in the scan and is never printed. An uncached call is still answered with an empty or unparseable canned reply, so the calls counted for it are a lower bound: each tier says it is not a worst case and names what the scan may add, one retry per uncached call and, when discovery is not cached, a reader call per sink the model proposes, up to `budget.max_calls`.

## Amendment: budget guidance for large repositories (#473)

Field runs on a 2847-file monorepo and a ~1.1k-file Kotlin backend ended incomplete at every tier with the default budget (`budget.max_tokens` 2,000,000, `budget.max_calls` 500, `budget.max_seconds` 7200), and nothing said what to change. The planner reserves a full reader step per sink (`reader.CallTokens` plus the 1024-token reply, times `--stability`): about 4,970 tokens at tier S, 7,220 at M and 11,920 at L. So 2M tokens plan at most 167 sinks at tier L, below its step cap of 1024 (which needs about 12.2M), while S (32) and M (256) reach their step caps first.

**The defaults stay fixed.** A budget scaled to the estimate would let the repository choose what the operator pays: a crafted repository adds sinks and raises its own spend, which threat-model M4 and ADR 0001 (the project file only tightens) exist to prevent. Raising the fixed defaults to the tier L step cap would make a first scan reserve six times the spend with no one asking for it. The default is the operator's cap; the estimate tells the operator what a larger repository needs.

**Estimate prints the values that complete the run.** When a tier's lower bound passes a limit, estimate prints `to finish, set at least` with each key over its limit, the least value that fits and the current one, says the user file or policy is where to raise them (the project file can only lower them), and offers the alternative of scanning a subdirectory or `--changed`. The values come from the same plan: when the token budget left sinks out, the tier is planned again with no token limit on a copy of the findings, still bounded by the step cap, and each added sink counts its reader calls and step reservation. Calls and tokens are lower bounds, like the calls estimate counts; seconds are calls × 5 s, and a need past the largest `budget.max_seconds` (86400) says to scan less. A need equal to a limit fits, since the gateway refuses only past it. When the repository's `creep.yaml` set a key over its limit, a raise in the user file or the policy's `defaults` does nothing (both apply before it), so the advice names that key and says to raise it in that `creep.yaml` or pass `--config`, which replaces it (`config.Resolved.FromProject`). This line replaces the earlier warnings that the reservations or uncached calls pass `budget.max_tokens` or `budget.max_calls`, so each overrun is said once. Sinks past the tier's step cap get a separate line, counted from the plan with no token limit (the planner marks them `budget` when tokens run out first): no budget reaches them. A scan that ends incomplete for `budget` prints the three keys with their values, points to `creep estimate` and gives the same alternatives; one that ends at `step_cap` says no budget raises it. Every value printed is a count or a config value, never repository text.

## Amendment: the planner's step cost (#520)

The #473 figures above made tier L, the strongest model, plan fewer sinks than tier M at the default budget (167 against 256). The cause was the unit, not the budget: the planner reserved each step as the gateway reserves a request, every byte of the tier's largest prompt and slice as one token plus the 1024-token reply, while the gateway replaces that reservation with the tokens the provider reports once the reply arrives (`gateway.Budget.settle`). On the testdata apps a tier L reader call sends under 1,000 tokens by the estimate's ratio, under a tenth of the 11,920 planned, so a tier L scan planned 167 sinks, read them, and stopped incomplete with most of `budget.max_tokens` unspent.

**Decision.** `planBudget` reserves an estimate of what the gateway settles a worst-slice step to: the tier's largest prompt and slice at the gateway's ratio (`gateway.EstimateTokens`, the 4.5 bytes per token that estimate and the command-model charge already share), plus the whole reply, once per `--stability` sample; a recipe hint adds its note at the same ratio. That is 1,902 tokens at tier S, 2,401 at M and 3,445 at L, so the default 2,000,000 plans 32 sinks at S and 256 at M (their step caps) and 580 at L; `budget.max_calls` (500) is then the limit a large tier L scan reaches first. The figure comes from the tier alone, so the planner still gets only IDs, enums, booleans and bounded numbers (invariant 3).

**Options not taken.** Per-tier default budgets would raise what a first scan may spend at tier L without the operator asking, and still plan by the wrong unit. A per-sink cost from the built slice needs slicing before planning and still makes L dearer per sink than M. Raising the default stays refused, as above.

**What still bounds spend.** The plan is not the cap. The gateway reserves every call's bytes and reply before sending and refuses any call past `budget.max_tokens` (M4, `gateway/budget_test.go:TestSendRefusesOverBudget`); the repository's `creep.yaml` can still only lower the budget (ADR 0001). When real spend runs ahead of the planned cost (a tokenizer denser than 4.5 bytes per token, every reply at its cap), the gateway refuses the next call and the reader lists that hypothesis and every later one as `budget`, in plan order: the same reason and exit 4 as a plan that skipped them, so ranking still decides what is read and the run never reads as complete.

**Estimate.** The least `budget.max_tokens` that `to finish, set at least` prints now follows the gateway's admission of one call at a time instead of adding every reservation: each uncached call's bytes at the ratio plus its reply cap, plus the largest gap between one call's reservation and what it settles to (a worst-slice reader call's included when the budget left sinks out, since it may come last), plus the unplanned sinks at the planner's step cost, and never less than a plan of every sink needs plus that gap. `cli/tierbudget_test.go` checks the sink counts per tier, that a plan never needs more than the budget (property test, with `planner/budget_property_test.go`), that the advised value admits every counted call in any order, and that estimate lists tier M's sinks past its step cap and leaves none out at tier L on a 300-sink repository.

**Not solved.** With `--stability 3` or more each hypothesis costs three tier L calls, and L plans fewer sinks than M's cap at the default budget (193 at three samples). The operator asked for that spend; estimate prints the budget that completes it.

## Amendment: plan against what is left (#544)

The #520 decision above still planned against the whole `budget.max_tokens` and never against `budget.max_calls`, although calibration and discovery spend from the same gateway budget before the plan and a resumed run is charged what its `egress.log` records (ADR 0032). With the step cost close to what a step settles to, a large tier L scan planned 580 sinks against `budget.max_calls` 500, and the gateway refused the rest at run time.

**Decision.** The scan plans against what the gateway has left at plan time: `gateway.Budget.Left` returns `budget.max_tokens` less the tokens counted and `budget.max_calls` less the calls started, never below zero, and changes nothing. The CLI folds the calls into the planner's token budget (`leftBudget`): a plan holds at most the steps both pay for, a step being one call per `--stability` sample, so the planner keeps one budget and still gets only IDs, enums, booleans and bounded numbers (invariant 3). The value only lowers the plan: nothing left plans nothing, every sink is listed `budget` and the run exits 4. The scan records it as the run step `plan:<tokens>:<calls>`; a resumed run, whose gateway is already charged with the reader calls it will serve from recordings, plans against the recorded value, capped at the configured limits, so it plans what the run planned; a damaged step refuses the resume (exit 2). The gateway stays the hard cap (M4). At the default budget a fresh tier L scan now plans 500 sinks, not 580.

**Estimate.** `estimate` plans the same way, against the configured limits less the uncached calibration and discovery requests it counted before the plan (at their settled cost). Its `to finish, set at least` values cover those requests plus every step of a plan of all sinks, in calls (cached reader calls included, since the plan counts them) and in tokens. `cli/planleft_test.go` checks the sink counts, the property that a plan never needs more tokens or calls than are left, the recorded value on resume, and estimate's advice.

**Trade-off.** A repeat scan whose reader replies are all cached still plans only the steps the calls left pay for, as it already did for tokens: the plan cannot know which steps the cache will serve.

## Amendment: the command-model charge is a bound (#488)

**Context.** Since #483 the gateway charged a command call its stdin and stdout bytes at 4.5 bytes per token, the ratio estimate uses. The first real measurement, 1,582 `claude -p` calls of creep runs read from Claude Code's own session records (2.1.327 and 2.1.337; Opus, Sonnet and Haiku; `gateway/testdata/command_usage/claude-code.csv`, numbers only), shows the provider billed 4.7 to 12 times that: the CLI adds a system prompt of about 5,400 to 9,000 tokens per call and bills hidden reasoning, neither on stdin nor stdout, and dense text (CJK, base64) bills more than 4.5 bytes per token.

**Decision.** A successful command call with no usage on stdout is charged one token per byte sent and received, the most a byte-level BPE or byte-fallback tokenizer bills for any text, plus `gateway.CommandOverheadTokens` (12,288) for what the CLI adds unseen. `EgressLog.Exec` adds the overhead to the reservation, which the request line logs, so admission, settling and a resumed log all count it. On the recorded sample this charges about 2.1 times the bill and covers every call but one the CLI answered in two internal turns, 19,325 tokens short (`gateway/command_usage_test.go`). The `egress.log` line contract is unchanged: `reserve`, `tokens` and `estimated` keep their fields and meaning.

**Options not taken.** Charging `max(reservation, estimate)` still misses the CLI's prompt and reasoning. Reading the usage the CLI prints (`--output-format json` for `claude` and `gemini`) would be exact, but it changes the command contract (an envelope per CLI, ADR 0014) and the args of two verified presets, which then need a live re-check; it stays a follow-up.

**Consequences.** `BytesPerTenTokens` no longer sets the command charge. Estimate and the planner still use it, so for a command model they plan more steps than the budget pays for and the gateway refuses the rest as `budget` (exit 4), as M4 records. The gemini preset's overhead is unmeasured; the overhead is re-measured when a preset's CLI changes.
