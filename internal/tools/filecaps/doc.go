// Command filecaps holds the repository's file length caps: AGENTS.md's 400
// lines for every .go file, whatever its build tags (testdata, the .git
// directory, the root bin/, dist/ and vendor/ and nested checkouts of other
// modules aside), the CI shell scripts (.github/scripts/*.sh, action/*.sh,
// #680) and the workflows (.github/workflows/*.yml, v0.11 review A11), and
// README.md's 160 lines, which keep it a front page whose details live in
// the wiki.
//
// It moved out of internal/tools/budget, which was at its architecture §6
// cap (v0.11 review A8): the caps share nothing with the budget's import,
// layer, reach and policy checks but the directories they skip, which both
// take from internal/tools/repotree. A capped name that is
// not a regular file is a problem, never read, so a FIFO cannot hang the
// check. `make budget` runs it. The package has no product code and the
// layers table (internal/tools/*) keeps it out of the binary.
package main
