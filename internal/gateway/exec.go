package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
)

// Outcomes of a command call on its result line, added to the HTTP ones.
const (
	OutcomeTimeout       = "timeout"
	OutcomeCommandFailed = "command_failed"
	OutcomeToolUse       = "tool_use"
)

// Exec is Send for a command model. call.Endpoint must be cmd.Endpoint();
// call.Header is ignored (a command gets credentials only through declared
// env names). The order and guarantees are Send's: consent for the command
// endpoint, the budget and a concurrency slot, then the payload file and
// the request line written and synced before the program starts, then the
// result line; a call refused before egress.log confirmed its request line
// carries ErrNotSent.
// The payload goes to the program's stdin byte for byte, and
// its stdout is the reply body, with Status 200 when it exited 0 and left
// its working directory empty.
//
// Every call reserves the #488 bound: one token per byte sent and the
// reply cap, plus CommandOverheadTokens for what the CLI adds unseen. A
// successful call is charged the count call.Usage reads from the CLI's
// envelope on stdout when plausibleCommandUsage accepts it (#561), else
// that bound for the bytes sent and received, which the result line and
// the Reply mark estimated (#483, #488). Either number replaces the
// reservation, so budget.max_tokens applies to command models as to HTTP
// ones. A failed call keeps its reservation spent.
func (l *EgressLog) Exec(ctx context.Context, cmd *Command, call Call) (*Reply, error) {
	if cmd == nil {
		return nil, notSent(errors.New("gateway exec: nil command"))
	}
	if call.Endpoint != cmd.endpoint {
		return nil, notSent(errors.New("gateway exec: call endpoint is not the command's endpoint"))
	}
	call.Payload = bytes.Clone(call.Payload)
	if _, err := checkCall(call); err != nil {
		return nil, notSent(err)
	}
	if l.consent == nil {
		return nil, notSent(fmt.Errorf("gateway call: %w", &ConsentError{Endpoint: cmd.endpoint, Err: errors.New("no consent configured")}))
	}
	if err := l.consent.checkKey(cmd.endpoint); err != nil {
		return nil, notSent(fmt.Errorf("gateway call: %w", err))
	}
	call.ReserveTokens = ReservedTokens(PriceCommandBound, call.ReserveTokens) // logged on the request line, so a resume charges it
	t, err := l.admitKey(ctx, cmd.endpoint, call.ReserveTokens)
	if err != nil {
		return nil, notSent(err)
	}
	return l.execAdmitted(ctx, cmd, call, t)
}

func (l *EgressLog) execAdmitted(ctx context.Context, cmd *Command, call Call, t *ticket) (*Reply, error) {
	id, err := l.logRequest(call, cmd.endpoint)
	if err != nil {
		// Refused before egress.log confirmed its request line: nothing was sent.
		t.cancel()
		return nil, notSent(err)
	}
	body, runErr := cmd.run(ctx, call.Payload)
	status := 0
	if runErr == nil {
		status = http.StatusOK
	}
	used, estimated := commandUsage(call, body, runErr)
	t.finish(status, runErr, used)
	if err := l.writeLine(commandResult(id, runErr, used, estimated)); err != nil {
		return nil, errors.Join(runErr, err)
	}
	if runErr != nil {
		return nil, fmt.Errorf("gateway call %s: %w", id, runErr)
	}
	return &Reply{ID: id, Status: status, Body: body, Tokens: used, TokensEstimated: estimated}, nil
}

// commandResult is the result line of a command call: no HTTP status, and
// the tokens commandUsage found, marked when they are an estimate.
func commandResult(id string, runErr error, used *Usage, estimated bool) resultLine {
	line := resultLine{V: logVersion, Type: "result", ID: id, Time: now(), Outcome: OutcomeResponse, Tokens: used, Estimated: estimated}
	switch {
	case runErr == nil:
	case errors.Is(runErr, ErrToolUse):
		line.Outcome = OutcomeToolUse
	case errors.Is(runErr, ErrResponseTooLarge):
		line.Outcome = OutcomeTooLarge
	case errors.Is(runErr, ErrCommandTimeout):
		line.Outcome = OutcomeTimeout
	case errors.Is(runErr, ErrCommandFailed):
		line.Outcome = OutcomeCommandFailed
	default:
		line.Outcome = OutcomeTransport
	}
	return line
}
