// Package repotree says which directories of the repository the build
// tooling's walks leave out, so tools/budget and tools/filecaps skip the same
// ones and a directory one of them checks cannot hide from the other (v0.11
// review, tester T3). It has no product code and the layers table
// (internal/tools/*) keeps it out of the binary.
package repotree
