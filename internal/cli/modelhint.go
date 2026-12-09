package cli

import (
	"errors"
	"fmt"
	"io"
)

// errNoModel is the error of a command that needs a model when none is set.
// printError follows it with modelHint, which a first-time user needs: the
// one-line error alone was typed into a shell as a command (#462).
var errNoModel = errors.New("no model is set: set model.preset, or model.endpoint and model.name (user config, --config or CREEP_POLICY)")

// errNoHTTPModel is errNoModel for a live bench, which runs only HTTP
// contracts: a preset there would only lead to the next error.
var errNoHTTPModel = errors.New("no model is set: a live bench needs model.contract openai or anthropic, model.endpoint and model.name (user config, --config or CREEP_POLICY)")

// modelHint is printed after errNoModel or errNoHTTPModel. The first %s says
// where to write it, the second is the example. Neither holds text from the
// scanned repository.
const modelHint = `Write it in %s (YAML file content, not a shell command), for example:

model:
%s
Run "creep init" for a project template and where every other setting goes.
`

const (
	presetExample = "  preset: claude-code\n"
	httpExample   = "  contract: openai\n  endpoint: http://127.0.0.1:11434/v1\n  name: qwen2.5-coder:1.5b\n"
	noHomeTarget  = "a file passed with --config or named by CREEP_POLICY (there is no home directory, so no user config file is read)"
)

// printModelHint names the file the loader reads as the user config, escaped
// like every printed error since the home directory comes from the
// environment. Without a home directory the loader reads no user file, so
// the hint names the layers that are still read.
func printModelHint(w io.Writer, example string) {
	target := noHomeTarget
	if path, ok := userConfigPath(); ok {
		target = "the user config file " + escapeControl(path)
	}
	fmt.Fprintf(w, modelHint, target, example)
}
