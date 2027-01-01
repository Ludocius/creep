package cli

import (
	"errors"
	"fmt"

	"github.com/Ludocius/creep/internal/gateway"
)

// cliExitMeanings names exit statuses a model CLI documents, by the
// program name gateway.Command.Program reports. A bare status number tells
// an operator nothing; gemini's 41 and 55 are the two a doctor run on a
// fresh machine hits (#418). Unlisted statuses keep the plain message.
var cliExitMeanings = map[string]map[int]string{
	"gemini": {
		41: "authentication failed: declare GEMINI_API_KEY (a Google AI Studio key) in model.env",
		55: "the working folder is untrusted: keep the gemini preset's --skip-trust in model.run",
	},
}

// explainCLIExit adds the meaning of a known model CLI exit status to err.
// The result still wraps err, so the exit code creep returns is unchanged.
func explainCLIExit(program string, err error) error {
	meaning := cliExitMeaning(program, err)
	if meaning == "" {
		return err
	}
	return fmt.Errorf("%w (%s)", err, meaning)
}

// cliExitMeaning is the meaning of the exit status in err, or "".
func cliExitMeaning(program string, err error) string {
	var exit *gateway.CommandExitError
	if !errors.As(err, &exit) {
		return ""
	}
	meaning, ok := cliExitMeanings[program][exit.Code]
	if !ok {
		return ""
	}
	return fmt.Sprintf("%s exit %d: %s", program, exit.Code, meaning)
}

// commandProgram is the model CLI's program name, or "" for an HTTP model.
func commandProgram(link modelLink) string {
	if link.command == nil {
		return ""
	}
	return link.command.Program()
}
