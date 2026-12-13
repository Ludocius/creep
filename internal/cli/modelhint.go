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

// configFileError is errNoModel or errNoHTTPModel from a run with --config,
// which replaces the user and project files, so the hint names that file
// instead of the user file (#514). Its message is the wrapped error's.
type configFileError struct {
	err        error
	configPath string
}

func (e *configFileError) Error() string { return e.err.Error() }
func (e *configFileError) Unwrap() error { return e.err }

// withConfigFile attaches the --config path to a no-model error; any other
// error, or a run without --config, is returned as is.
func withConfigFile(err error, configPath string) error {
	noModel := errors.Is(err, errNoModel) || errors.Is(err, errNoHTTPModel)
	if configPath == "" || !noModel {
		return err
	}
	return &configFileError{err: err, configPath: configPath}
}

// printModelHint names the file to write the model in, escaped like every
// printed error since the path comes from the environment or the command
// line: the --config file when err carries one, else the file the loader
// reads as the user config. Without a home directory the loader reads no
// user file, so the hint names the layers that are still read.
func printModelHint(w io.Writer, err error, example string) {
	fmt.Fprintf(w, modelHint, hintTarget(err), example)
}

func hintTarget(err error) string {
	var cf *configFileError
	if errors.As(err, &cf) {
		return "the --config file " + escapeControl(cf.configPath) +
			", which replaces the user config file and ./" + projectFile + ", so neither is read"
	}
	if path, ok := userConfigPath(); ok {
		return "the user config file " + escapeControl(path)
	}
	return noHomeTarget
}
