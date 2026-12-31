// Package presetslive guards the scheduled live doctor run of the model CLI
// presets: .github/workflows/presets-live.yml and its script
// .github/scripts/presets-live.sh (#419).
// presets-live.sh sources .github/scripts/presets-live-confined.sh for
// confined-doctor (#680); the script tests exercise it through the real
// entry point.
//
// The workflow is the only place CI holds model API keys, so its shape is a
// protection: it runs only on a schedule or a dispatch, never on a pull
// request; a job whose key is billed runs only on a dispatch, so the schedule
// costs nothing (#806); every job runs in the presets-live environment; a secret appears
// only in the env of a doctor step, by its own name, never on argv; and each
// CLI is installed with npm ci, no install script, from a committed lockfile
// in .github/presets-live/ that pins it at the version its preset header
// says was checked, every package with a sha512 integrity, under an exact
// Node release. Each tools-on control, where the model's tool calls run,
// runs only as a throwaway user that cannot read the runner user's files,
// with the tools kept narrow (codex's sandbox network pinned off, claude
// with only Write, gemini approving edits only, its web tools excluded), and must name the
// tools-off flag (#660); no doctor output
// holding 8 characters of the key, raw or base64, is printed. A preset
// that names an output envelope (claude-code, gemini) must also show, in
// the doctor run's egress.log, the usage its CLI reported on every call,
// never an estimate (#643), at the counts the CLI printed in its own
// envelope for each call, which a shim keeps and jq counts (#660). The
// gemini job then reads that run's session records with tools/commandusage,
// in a step with no key, so a change of the CLI's session layout fails the
// check (#681). The
// script tests run it under bash with a fake creep on PATH in t.TempDir(),
// so they need no key, network or CLI; they skip on Windows, where the
// workflow does not run, and CI runs them on Linux. The package has no
// product code and the layers table (internal/tools/*) keeps it out of the
// binary.
package presetslive
