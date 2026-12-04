// Package codeowners reads the Security-sensitive section of
// .github/CODEOWNERS, the one list of security-sensitive paths (#434).
//
// Two checks read it: the doc lint proves every trust-boundary package of
// docs/threat-model.md has an entry there, and prcheck fails a pull request
// that changes a listed path without the security-sensitive label (#445).
// Sharing one parser and one matcher keeps both checks reading the same list
// the same way. The section is delimited by explicit start and end comments
// so an entry's membership never depends on blank lines, and it holds only
// literal patterns, so matching needs no glob engine that could drift from
// GitHub's.
package codeowners
