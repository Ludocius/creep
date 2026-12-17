package gateway

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Acceptance (#715): a call refused before its request line carries
// ErrNotSent, so a caller counting the requests sent agrees with
// egress.log; a call whose request line was written never does, even when
// the model failed. The wrapped refusal keeps its type and its message.
func TestErrNotSentMatchesEgressLog(t *testing.T) {
	echo := fakeCommand(t, "echo", 10*time.Second)
	failing := fakeCommand(t, "exit3", 10*time.Second)
	srv := newModelServer(t, "ok")
	exec := func(c *Command, call Call) func(context.Context, *EgressLog) error {
		return func(ctx context.Context, l *EgressLog) error { _, err := l.Exec(ctx, c, call); return err }
	}
	send := func(client *Client) func(context.Context, *EgressLog) error {
		return func(ctx context.Context, l *EgressLog) error {
			_, err := l.Send(ctx, client, testCall(srv.url("/v1")))
			return err
		}
	}
	unlabeled := commandCall(echo, "x")
	unlabeled.Purpose = ""
	elsewhere := commandCall(echo, "x")
	elsewhere.Endpoint = "command://x-0123456789abcdef"
	tests := []struct {
		name        string
		consent     *Consent
		budget      *Budget
		call        func(context.Context, *EgressLog) error
		wantNotSent bool
		wantAs      any // a pointer to the error type errors.As must still find
		wantLogged  int // request lines in egress.log
	}{
		{"exec consent refused", newConsent(t, ConsentOptions{}), roomyBudget(t), exec(echo, commandCall(echo, "x")), true, new(*ConsentError), 0},
		{"exec budget refused", allowAllConsent(t), newBudget(t, BudgetOptions{MaxTokens: 10, MaxCalls: 1}), exec(echo, commandCall(echo, "x")), true, new(*BudgetError), 0},
		{"exec invalid label", allowAllConsent(t), roomyBudget(t), exec(echo, unlabeled), true, nil, 0},
		{"exec other endpoint", allowAllConsent(t), roomyBudget(t), exec(echo, elsewhere), true, nil, 0},
		{"exec model failed after the request line", allowAllConsent(t), roomyBudget(t), exec(failing, commandCall(failing, "x")), false, new(*CommandExitError), 1},
		{"exec sent", allowAllConsent(t), roomyBudget(t), exec(echo, commandCall(echo, "{}")), false, nil, 1},
		{"send consent refused", newConsent(t, ConsentOptions{CI: true}), roomyBudget(t), send(srv.client(t)), true, new(*ConsentError), 0},
		{"send nil client", allowAllConsent(t), roomyBudget(t), send(nil), true, nil, 0},
		{"send budget refused", allowAllConsent(t), newBudget(t, BudgetOptions{MaxTokens: 1, MaxCalls: 1}), send(srv.client(t)), true, new(*BudgetError), 0},
		{"send sent", allowAllConsent(t), roomyBudget(t), send(srv.client(t)), false, nil, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := runDir(t)
			l, err := OpenEgressLog(dir, tt.consent, tt.budget)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			err = tt.call(context.Background(), l)
			if got := errors.Is(err, ErrNotSent); got != tt.wantNotSent {
				t.Fatalf("errors.Is(%v, ErrNotSent) = %t, want %t", err, got, tt.wantNotSent)
			}
			if tt.wantAs != nil && !errors.As(err, tt.wantAs) {
				t.Errorf("errors.As(%v, %T) = false: the wrapper hid the refusal's type", err, tt.wantAs)
			}
			if logged := requestLines(t, dir); logged != tt.wantLogged {
				t.Errorf("egress.log holds %d request lines, want %d", logged, tt.wantLogged)
			}
		})
	}
}

// The marker adds nothing to the message: the CLI prints the refusal as
// before, once.
func TestNotSentKeepsMessage(t *testing.T) {
	inner := &ConsentError{Endpoint: "https://api.example.com:443"}
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"consent", notSent(inner), inner.Error()},
		{"wrapped", notSent(errors.Join(inner)), inner.Error()},
		{"nil", notSent(nil), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.err == nil {
				if tt.want != "" {
					t.Fatal("nil error, want a message")
				}
				return
			}
			if got := tt.err.Error(); got != tt.want {
				t.Errorf("Error() = %q, want %q", got, tt.want)
			}
		})
	}
}

func requestLines(t *testing.T, dir string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, egressLogName))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return bytes.Count(data, []byte(`"type":"request"`))
}
