package gateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// probeTimeout bounds creep update's run of the new binary's version.
const probeTimeout = 30 * time.Second

// maxProbeOutput bounds what that run may print.
const maxProbeOutput = 64 << 10

// ErrProbe means the new binary did not run version or printed something
// other than its version line.
var ErrProbe = errors.New("new binary failed its version check")

// ProbeRelease runs "<path> version --log-level error" and returns the
// version its first line names ("creep v0.12.0" gives "v0.12.0"). creep
// update calls it on the binary it extracted, only after the release's
// signature and digest verified, before it replaces anything: a binary
// that does not run on this host, or reports another version than the tag
// it was signed as, is never installed. The program gets no environment,
// its own directory as working directory, a timeout and an output cap.
func ProbeRelease(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out := &cappedBuffer{max: maxProbeOutput, onFull: cancel}
	cmd := exec.CommandContext(ctx, path, "version", "--log-level", "error") //nolint:gosec // G204: the path is the verified release binary creep just extracted
	cmd.Env = []string{}
	cmd.Dir = filepath.Dir(path)
	cmd.Stdout = out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%w: %w", ErrProbe, err)
	}
	if out.isFull() {
		return "", fmt.Errorf("%w: more than %d bytes of output", ErrProbe, maxProbeOutput)
	}
	first, _, _ := bytes.Cut(out.bytes(), []byte("\n"))
	version, ok := strings.CutPrefix(strings.TrimSpace(string(first)), "creep ")
	if !ok || version == "" {
		return "", fmt.Errorf("%w: first line is not \"creep <version>\"", ErrProbe)
	}
	return version, nil
}
