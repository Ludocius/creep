# ADR 0046: A severity rubric anchors the tester's and auditor's ratings

- **Status:** Accepted (2026-12-17, maintainer)
- **Date:** 2026-12-17
- **Deciders:** @Ludocius
- **Amends:** [ADR 0041](0041-agent-definitions.md) (the tester and auditor definitions and the review template)
- **Fitness function:** the row "Agent loop cannot erode" of [architecture.md §9](../architecture.md#9-fitness-functions) (`tools/budget:TestCheckPolicySeverityRubric`, `TestSeverityRubricFloors`, `TestCheckPolicyEachPhrase`)

## Context

ADR 0041 put the severity words in the review template once, defined only as "real impact: exploitability, who can trigger it, existing mitigations". Eval #717 (20 reviewer runs per variant over 10 past pull requests) found that the tester and the auditor rate confirmed defects one or two levels low: #702 (a wall-clock cap on redaction, so a file was sent or refused depending on machine load; recorded High) was rated Medium or Low in every run, and the merge was allowed. #591 (a blank literal that let a masked value through) was recorded Low at the time (auditor A3) and is High under this rubric, since a shape `main` masks reached the model unredacted. Runs of the same agent on the same pull request also flipped PASS and FAIL (#613, #593). Each run reasoned the impact down from mitigations elsewhere ("the deadline bounds it") or from who can trigger it ("needs a crafted repository"), although the scanned repository is the attacker (threat-model §3).

## Options

| Option | Pros | Cons |
|---|---|---|
| A. Keep "real impact" alone | Nothing to maintain | The eval shows ratings drift low and flip between runs |
| B. A rubric of severity floors in the review template, anchored to the invariants, assets and result honesty, with worked examples; the tester and auditor definitions point to it, pinned by the policy guard | One place, as ADR 0041 wants; the floors name what creep protects; the guard keeps the rule from being dropped | A floor can over-rate a defect the rubric did not foresee; the rubric is an instruction, not a proof |
| C. Copy a rubric into each definition | Each agent sees it without opening the template | Two copies drift; ADR 0041 keeps severity words once |

## Decision

B. `docs/review-template.md` gains a "Severity rubric": a table of floors (Critical for model or repository output run on the host; High for any path that sends repository text unredacted or stops masking a shape `main` masks, a network path outside the gateway or to an unconfigured host, text reaching the planner, a result or exit code that depends on machine speed or load when it can flip a gate or decide what is sent, a run that missed work reading as complete, the project file loosening the operator's settings, a printed secret, a required check made red or a speed-bound test), the arguments that never lower a floor, the cases that have no floor (listed residuals, hardening with no path, docs gaps, nondeterminism that cannot flip a gate) and the #702 and #591 worked examples. `tester.md` and `auditor.md` each carry the sentence "Rate each finding with the severity rubric in docs/review-template.md: never below the floor it names for a confirmed defect.", and the template the sentence defining a floor and the three arguments that never lower one, each as a whole bullet line so no clause can be appended to bend it; `internal/tools/budget/policy.go` requires them all. The loop order, the roles, the tools and the blocking rule do not change; the pentester definition is untouched and rates by the same template.

## Consequences

- A confirmed defect of a listed kind blocks the merge as High even when a run would reason it lower; a finding with no floor is rated as before.
- Dropping or bending the rubric sentence in either definition, or the floor sentence in the template, fails `make budget`; `TestSeverityRubricFloors` fails when a floor for an invariant or result honesty, or a worked example, leaves the committed template.
- Acceptance is measured by re-running the #717 eval set (2 runs) on #702 and #591 after merge: their defect must rate High in at least 3 of 4 runs, with no new false BLOCK on #631, #700 and #641. If it does not, the rubric is revised in a new pull request under this ADR.
