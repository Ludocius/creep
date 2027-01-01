// Package rulefile reads the gitleaks-format rules files that say which
// secrets creep masks.
//
// It exists apart from package redact because reading a rules file is not
// masking text: it runs once per process, on files embedded in the binary,
// and never sees a byte of the scanned repository. redact compiles what Parse
// returns and owns the files themselves, their pinned hash and the detectors.
//
// The reader takes only the TOML subset those files use, and anything outside
// it is an error: a key dropped in silence would be a secret type that leaves
// unmasked.
package rulefile
