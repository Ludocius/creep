# Review template

Every agent in the loop (tester, pentester, auditor) posts exactly one PR comment in this shape ([ADR 0041](adr/0041-agent-definitions.md)). Keep it short: one line per criterion, one row per finding.

```markdown
## <Role> verdict: <PASS | FAIL | ALLOW | BLOCK>

Scope: PR #<n>, head <sha>, issue #<n>. Ran: <commands>.

| Criterion | Result | Evidence |
|---|---|---|
| <acceptance criterion or check> | pass / fail / not verified | <file:line, test name or command output> |

| ID | Severity | Where | Finding | Fix |
|---|---|---|---|---|
| T1 | Critical / High / Medium / Low / Info | `path:line` | <what is wrong and who can trigger it> | <smallest fix> |

Not verified: <what could not be checked and why, or "none">.
```

- **Heading:** `## Tester verdict: PASS|FAIL`, `## Pentester review` (no verdict word; findings decide), `## Auditor verdict: ALLOW|BLOCK`.
- **IDs:** `T` tester, `P` pentester, `A` auditor, numbered per PR.
- **Severity** is real impact, rated with the severity rubric below. A confirmed Critical or High blocks the merge.
- No findings: write `No findings.` instead of the second table.

## Severity rubric

Severity is real impact: exploitability, who can trigger it, existing mitigations ([ADR 0046](adr/0046-severity-rubric.md)). It is anchored to what creep protects: the assets of [threat-model.md §1](threat-model.md#1-assets), the [AGENTS.md invariants](../AGENTS.md#invariants--never-break-these) and [result honesty](threat-model.md#6-result-honesty). A severity floor is the least a confirmed defect of that kind is rated. Rate above a floor when the impact is worse, never below it.

| Confirmed defect | Floor | Anchor |
|---|---|---|
| Model output, or anything the scanned repository wrote, runs on the host or chooses what creep runs | Critical | Invariant 4, A4 |
| Any path that can send repository text to a model endpoint, `egress.log` or `payloads/` unredacted, or a redaction change that stops masking a shape `main` masks (a bypass, not a residual R10 already lists) | High | Invariant 2, A1, A2, A6, R10 |
| A network call or connection outside `internal/gateway`, or to a host the operator did not configure | High | Invariants 1 and 5 |
| Repository or model text that can reach the planner | High | Invariant 3, R1, M2 |
| A result, report or exit code that depends on machine speed or load, a wall clock, scheduling or map order, when it can flip a gate (exit 0 against 1 or 4) or decide whether a file is sent, refused or marked covered | High | A5, result honesty |
| A run that missed work exits 0 or reads as complete | High | A5, ADR 0007 |
| The scanned repository's `creep.yaml` loosens a limit, a gate or a destination the operator set | High | R4, R5 |
| A key, token or secret printed to a log, an error or a report | High | A3, M6 |
| A required check made red by the change, or a test whose result depends on machine speed | High | AGENTS.md review lessons |

These do not lower a floor:

- "It needs a crafted repository": the scanned repository is the attacker (threat-model §3).
- "It only happens on a slow or loaded machine": CI runners and laptops are loaded; a result that changes with load is the defect.
- "Another layer also bounds it" (the scan deadline, the budget, a later check), unless you name the test or check that stops this exact input (`file:line`).

A floor applies only to a confirmed defect the change introduces or leaves reachable in what it touches: confirm it with a test, a reproduction or a `file:line` trace, or report it as Info with what would confirm it. A residual the threat model already lists with its tests, missing hardening with no path to the asset, a docs gap or nondeterminism that cannot flip a gate (wording, the order of a list) has no floor: rate it by impact, usually Medium or lower.

Worked examples:

- **#702, wall-clock redaction cap: High.** The first version bounded `redact.File` with a time limit (`MaxFileTime`, `ErrFileTooSlow`). The same file was redacted and sent on an idle runner but refused as `redact_failed` (exit 4) on a loaded one, and a required test failed under `-race`. A result that depends on machine speed and flips the exit code: floor High, not Medium because "the deadline bounds it anyway". The fix counts work instead of reading a clock (R12a).
- **#591, blank literal: High.** Recorded Low at the time (auditor A3); High under this rubric. Sparing prose in a concatenation counted blank literals, so `token = "" + "<value>"` was sent unmasked although `token = "<value>"` alone is masked. A shape `main` masks reached the model unredacted: floor High, not Low because "a test can be added" or "concatenation is rare". The fix counts only non-blank literals.
- **No floor:** a prose string under a generic key that R10 lists as a residual, an ADR missing for a docs change, or a report line worded differently between runs. Rate each by impact; none blocks on its own.
