// Command prcheck fails a pull request that claims the docs-only shortcut
// but changes more than documentation, or changes the agent-loop policy
// without an ADR.
//
// AGENTS.md lets a documentation-only change run only the auditor. The
// claim was a self-declared checkbox that nothing compared with the files
// the PR changes (#57). The CI docs-only job runs this command on every
// opened, edited, reopened or updated pull request: when the body ticks the
// Documentation-only box, every changed path must fit the shortcut as
// AGENTS.md defines it: only *.md files or docs/, and not code, workflows,
// settings (docs/adr/dependencies.txt, which make budget reads, included), a
// Makefile, a policy file (AGENTS.md, CLAUDE.md, CONTRIBUTING.md,
// docs/model-presets.md, docs/releasing.md, the PR template, the review
// template), GOVERNANCE.md, SECURITY.md or anything under docs/adr/ (ADR
// 0018). A body that does not tick the box claims nothing and passes;
// the full loop applies to it.
//
// Every pull request that changes the policy guard or a policy file must
// also add or modify a decision record (docs/adr/NNNN-*.md, not the
// template) that is still a regular file after the change (#56, ADR 0018
// amendment). Policy here means CLAUDE.md, CONTRIBUTING.md,
// docs/model-presets.md, docs/releasing.md (ADR 0052), the PR template, a nested AGENTS.md, internal/tools/budget/policy*.go,
// internal/tools/prcheck and the loop ADRs 0002, 0004, 0005, 0006 and 0018;
// the root AGENTS.md counts unless only its "## Current state" section
// differs from the base, so the update after each merge needs no ADR. Which
// ADR, and whether it records the change, stays with review.
//
// Every pull request title must be Conventional Commits, type(scope)!:
// subject with a standard type, because a squash merge makes it the commit
// subject on main, and every non-merge commit must carry a Signed-off-by
// trailer (DCO, #435, ADR 0018 amendment). The commits come from git log
// over HEAD^1..HEAD^2 of the merge checkout; their count must equal the
// event's, so a shallow or wrong range fails closed.
//
// A pull request that changes a path in the Security-sensitive section of
// .github/CODEOWNERS, read from the base and from the head, must carry the
// security-sensitive label, which only maintainers apply, or the release
// App on its own package pull request (#445, #452); the job runs again when
// a label changes.
//
// With -ci-scope it only classifies the changed files for CI (ADR 0018
// amendment, 2026-11-23): it prints docs_only=true when every path fits the
// shortcut, sits at the root or under docs/ and is read by no check
// (checkedDocs), so the heavy CI jobs may skip, and docs_only=false
// otherwise. The changes workflow runs it from the base commit.
//
// It reads only the event payload GitHub writes to disk, the changed-file
// list, the commits and the base AGENTS.md and CODEOWNERS from git, and the checked-out
// tree, so it makes no network call. Inputs it cannot read, and an event
// without a pull request, fail the check (exit 2). The box is found in the
// raw body, comments and blockquotes included, so a parser mismatch with
// GitHub can only fail the check.
//
// It is a static backstop for honest mistakes, not proof: a PR controls the
// code its own checks run, and a PR that edits this command or its workflow
// is not documentation-only. Review stays required.
package main
