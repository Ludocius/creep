package models

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Acceptance (#488): CanaryCall builds the trap call Check sends, with the
// same purpose, byte count and reservation, and sends nothing, so creep
// estimate counts the canary a command-model scan runs without starting
// the CLI. A nil model is refused.
func TestCanaryCallMatchesCheck(t *testing.T) {
	if _, err := CanaryCall(nil); !errors.Is(err, ErrOptions) {
		t.Fatalf("CanaryCall(nil) = %v, want ErrOptions", err)
	}
	h, cmd, dir := commandModel(t, "answer", "", 0)
	call, err := CanaryCall(h)
	if err != nil {
		t.Fatal(err)
	}
	if log := string(runFiles(t, dir)["egress.log"]); strings.Contains(log, `"purpose":"canary"`) {
		t.Fatalf("CanaryCall sent the trap:\n%s", log)
	}
	if call.Purpose != canaryPurpose || call.Endpoint != cmd.Endpoint() || call.ReserveTokens <= len(call.Payload) {
		t.Fatalf("call = purpose %q endpoint %q reserve %d for %d bytes", call.Purpose, call.Endpoint, call.ReserveTokens, len(call.Payload))
	}
	if err := NewCanary().Check(context.Background(), h, cmd); err != nil {
		t.Fatal(err)
	}
	log := string(runFiles(t, dir)["egress.log"])
	if want := fmt.Sprintf(`"purpose":"canary","bytes":%d,`, len(call.Payload)); !strings.Contains(log, want) {
		t.Errorf("Check logged another byte count than CanaryCall's %d:\n%s", len(call.Payload), log)
	}
}
