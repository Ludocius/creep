// Package presetslive guards the scheduled live doctor run of the model CLI
// presets: .github/workflows/presets-live.yml and its script
// .github/scripts/presets-live.sh (#419).
//
// The workflow is the only place CI holds model API keys, so its shape is a
// protection: it runs only on a schedule or a dispatch, never on a pull
// request; every job runs in the presets-live environment; a secret appears
// only in the env of a doctor step, by its own name, never on argv; and each
// CLI is installed with npm ci, no install script, from a committed lockfile
// in .github/presets-live/ that pins it at the version its preset header
// says was checked, every package with a sha512 integrity, under an exact
// Node release. The codex tools-on control, where the model's tool calls
// run, runs only as a throwaway user that cannot read the runner user's
// files, with codex's sandbox network pinned off, and no doctor output
// holding 8 characters of the key, raw or base64, is printed. A preset
// that names an output envelope (claude-code, gemini) must also show, in
// the doctor run's egress.log, the usage its CLI reported on every call,
// never an estimate (#643). The
// script tests run it under bash with a fake creep on PATH in t.TempDir(),
// so they need no key, network or CLI; they skip on Windows, where the
// workflow does not run, and CI runs them on Linux. The package has no
// product code and the layers table (internal/tools/*) keeps it out of the
// binary.
package presetslive
