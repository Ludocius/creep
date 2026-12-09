// Package sitedocs keeps the documentation site's command reference
// (website/docs/commands, ADR 0042) in step with the CLI, so a command or
// flag cannot ship without a page and a page cannot show a flag creep does
// not have (#460).
//
// Its test runs `creep help` through internal/cli and checks the site:
// every command has website/docs/commands/<name>.md with a "# `creep
// <name>`" heading, every flag has a "## `--flag`" heading in flags.md, no
// command page exists for a command creep lacks, and every creep command
// line shown in a code span or block of any page uses a real command and
// real flags.
//
// It also guards .github/workflows/pages.yml, which deploys the site
// (threat model S11): no token at the top, a read-only token for every job
// but the deploy job, which runs only on main with exactly pages and
// id-token write, actions pinned by commit SHA, no persisted checkout
// credentials and no secret. It reads files only; it is build tooling that
// the layers table (internal/tools/*) keeps out of the binary.
package sitedocs
