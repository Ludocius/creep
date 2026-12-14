// Command notices writes THIRD_PARTY_NOTICES, the copyright notices,
// licenses and NOTICE files of the Go code linked into the creep release
// binary, which every release archive ships beside LICENSE and NOTICE (#639).
//
// The BSD-3-Clause licenses of the Go distribution and golang.org/x modules
// and the MIT licenses of the other modules ask for their text in every
// binary redistribution, and the Apache-2.0 license asks for a module's
// NOTICE file too; the SBOM names each license but does not reproduce it.
//
// The linked set comes from `go list -deps ./cmd/creep` for every goos ×
// goarch of .goreleaser.yaml with cgo off, so test-only modules stay out.
// For each linked package it reads the license files (LICENSE in either
// spelling, COPYING, NOTICE, PATENTS and their variants) in the package's directory
// and in every directory above it up to its module root, or up to GOROOT for
// the standard library, so a nested license that covers linked code (the
// standard library's vendored golang.org/x code) is kept as well. Main-module
// packages are creep's own and covered by LICENSE and NOTICE. A module with
// no license file, a package outside its module root or a license file that
// is not a regular file is an error, so the file can never drop a module
// quietly. Each distinct text appears once, under every file that carries it.
// Module versions are left out, so a dependency bump that keeps the license
// does not make the file stale.
//
// `make notices` writes the file. `make check` runs it with -check, which
// fails when THIRD_PARTY_NOTICES differs from what it would write, so adding
// or removing a linked module, or a license text change, fails CI until the
// file is regenerated.
//
// It is stdlib-only build tooling that reads the module cache and runs only
// the go command; the layers table (internal/tools/*) keeps it out of the
// binary.
package main
