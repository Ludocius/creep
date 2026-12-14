package calibrate

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Ludocius/creep/internal/state"
)

// warmCache is the calibration the cache tests start from: one RunCached of
// a fresh cacheEnv at calibrated. Every such run measures the same model
// with the same seed, secret and clock, and under -race each takes seconds,
// so it is measured once and planted in each test's own store (#646).
var warmCache struct {
	once sync.Once
	key  string
	file []byte
	cal  Calibration
}

// warm stores in e the calibration RunCached at calibrated stores, and
// returns a copy of what that run returned. The planted file must equal
// the measured run's byte for byte, so a test starts from exactly what
// RunCached wrote.
func (e *cacheEnv) warm(t *testing.T) Calibration {
	t.Helper()
	warmCache.once.Do(func() { measureWarmCache(t) })
	if warmCache.file == nil {
		t.Fatal("the warm calibration was not measured; see the test that failed measuring it")
	}
	raw, err := json.Marshal(warmCache.cal.Result)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.store.SaveCalibration(warmCache.key, state.Calibration{At: calibrated, Result: raw}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(e.cacheFile(t)) //nolint:gosec // G304: the test's own temp cache dir
	if err != nil || !bytes.Equal(got, warmCache.file) {
		t.Fatalf("planted calibration differs from the measured one (%v):\n%s\nwant\n%s", err, got, warmCache.file)
	}
	// A Result decoded afresh, so parallel tests never share its slices.
	c := warmCache.cal
	c.Result = Result{}
	if err := json.Unmarshal(raw, &c.Result); err != nil {
		t.Fatal(err)
	}
	return c
}

// measureWarmCache runs the first calibration for real and keeps its file;
// a failure leaves warmCache.file nil, so every later warm call fails too.
func measureWarmCache(t *testing.T) {
	t.Helper()
	e := newCacheEnv(t)
	c, calls := e.run(t, e.options(t, calibrated))
	if c.Cached || calls == 0 || !c.At.Equal(calibrated) {
		t.Fatalf("first run: cached=%v calls=%d at=%v; want a fresh run at %v", c.Cached, calls, c.At, calibrated)
	}
	path := e.cacheFile(t)
	file, err := os.ReadFile(path) //nolint:gosec // G304: the test's own temp cache dir
	if err != nil {
		t.Fatal(err)
	}
	warmCache.key = strings.TrimSuffix(filepath.Base(path), ".json")
	warmCache.cal = c
	warmCache.file = file
}
