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

// Acceptance (#715): the two refusals that need their own setup also carry
// ErrNotSent and leave no request line: a wait for a concurrency slot ended
// by ctx, and a request line the log could not write (a closed log).
func TestErrNotSentWaitAndLogWrite(t *testing.T) {
	srv := newModelServer(t, "ok")
	echo := fakeCommand(t, "echo", 10*time.Second)
	busy := func(b *Budget, key string) {
		if err := b.limiter(key).acquire(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	tests := []struct {
		name string
		// prepare fills the slot or closes the log before the call.
		prepare func(l *EgressLog, b *Budget)
		call    func(ctx context.Context, l *EgressLog) error
		want    error
	}{
		{"send wait ended by ctx", func(_ *EgressLog, b *Budget) { busy(b, "http://127.0.0.1:"+srv.port) },
			func(ctx context.Context, l *EgressLog) error {
				_, err := l.Send(ctx, srv.client(t), testCall(srv.url("/v1")))
				return err
			}, context.Canceled},
		{"exec wait ended by ctx", func(_ *EgressLog, b *Budget) { busy(b, echo.Endpoint()) },
			func(ctx context.Context, l *EgressLog) error {
				_, err := l.Exec(ctx, echo, commandCall(echo, "{}"))
				return err
			}, context.Canceled},
		{"send request line not written", func(l *EgressLog, _ *Budget) { _ = l.Close() },
			func(_ context.Context, l *EgressLog) error {
				_, err := l.Send(context.Background(), srv.client(t), testCall(srv.url("/v1")))
				return err
			}, nil},
		{"exec request line not written", func(l *EgressLog, _ *Budget) { _ = l.Close() },
			func(_ context.Context, l *EgressLog) error {
				_, err := l.Exec(context.Background(), echo, commandCall(echo, "{}"))
				return err
			}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := runDir(t)
			b := newBudget(t, BudgetOptions{MaxTokens: 1 << 20, MaxCalls: 10, MaxConcurrency: 1})
			l, err := OpenEgressLog(dir, allowAllConsent(t), b)
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			tt.prepare(l, b)
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			err = tt.call(ctx, l)
			if !errors.Is(err, ErrNotSent) || (tt.want != nil && !errors.Is(err, tt.want)) {
				t.Fatalf("err = %v, want ErrNotSent (and %v)", err, tt.want)
			}
			if logged := requestLines(t, dir); logged != 0 {
				t.Errorf("egress.log holds %d request lines, want none", logged)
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
