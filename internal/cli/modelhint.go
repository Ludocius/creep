package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// errNoModel is the error of a command that needs a model when none is set.
// printError follows it with modelHint, which a first-time user needs: the
// one-line error alone was typed into a shell as a command (#462).
var errNoModel = errors.New("no model is set: set model.preset, or model.endpoint and model.name (user config, --config or CREEP_POLICY)")

// modelHint is printed after errNoModel. %s is the user config path, the
// only variable part; it comes from the home directory, never the scanned
// repository.
const modelHint = `Write it in the user config file %s (YAML file content, not a shell command), for example:

model:
  preset: claude-code

Run "creep init" for a project template and where every other setting goes.
`

// printModelHint names the user config file as an absolute path for this OS,
// escaped like every printed error, since the home directory comes from the
// environment.
func printModelHint(w io.Writer) {
	fmt.Fprintf(w, modelHint, escapeControl(userConfigPath()))
}

// userConfigPath is the absolute user config path, or the "~/" form when
// there is no home directory, as in some CI containers.
func userConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "~/" + userConfig
	}
	path, err := filepath.Abs(filepath.Join(home, filepath.FromSlash(userConfig)))
	if err != nil {
		return "~/" + userConfig
	}
	return path
}
