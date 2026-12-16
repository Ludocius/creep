// Package filerole says what a repository file is for (production, test,
// build or generated) from its path alone, so the planner can spend a
// partial budget on production code first.
//
// The planner spends a partial budget in its own order, and without a role
// every sink ranks the same, so the walk's alphabetical order decided:
// gradlew, build scripts, migrations and src/test before production code
// (#479). Of reads the path here, outside the planner, and only the enum
// reaches the planner (invariant 3). A role only orders the plan: it never
// skips a sink, and a sink the budget leaves out is still listed. The rules
// are names alone, so a repository can choose its role by its layout
// (threat model R31); a name matching no rule is production, never demoted,
// and a directory name never demotes code that a known production root
// (src/main/) or the go tool (any .go file but _test.go and testdata/)
// ships (#492). CI configuration ranks with production code (#491).
//
// It reads no file: the rules are path tables and string matching only.
package filerole
