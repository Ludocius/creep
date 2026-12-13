package calibrate

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func mustKeyFields(t *testing.T, opts CacheOptions, tasks []Task) cacheKeyFields {
	t.Helper()
	f, err := keyFields(opts, tasks)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// envSecret is a model.env value that must never reach the cache, built
// at run time so no committed line looks like a credential.
var envSecret = "sk-" + "calibration-env-value-0123456789"

// model.env values are part of the key (#385 review A1): a value can pick
// the model a CLI runs, so another value is another model and is measured
// again, while the same values hit. Only a keyed digest reaches the key.
func TestCacheKeyedOnModelEnvValues(t *testing.T) {
	t.Parallel()
	first := []string{"ANTHROPIC_MODEL", "claude-haiku-5-5", "ANTHROPIC_API_KEY", envSecret}
	tests := []struct {
		name string
		env  []string
		hit  bool
	}{
		{"same names and values", first, true},
		{"another value", []string{"ANTHROPIC_MODEL", "claude-sonnet-5-5", "ANTHROPIC_API_KEY", envSecret}, false},
		{"a rotated key", []string{"ANTHROPIC_MODEL", "claude-haiku-5-5", "ANTHROPIC_API_KEY", envSecret + "x"}, false},
		{"another name", []string{"GEMINI_MODEL", "claude-haiku-5-5", "ANTHROPIC_API_KEY", envSecret}, false},
		{"value moved to the name", []string{"ANTHROPIC_MODELclaude-haiku-5-5", "", "ANTHROPIC_API_KEY", envSecret}, false},
		{"no model.env", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newCacheEnv(t)
			opts := e.options(t, calibrated)
			opts.ModelEnv = first
			e.run(t, opts)
			later := e.options(t, calibrated.Add(time.Hour))
			later.ModelEnv = tt.env
			got, calls := e.run(t, later)
			if got.Cached != tt.hit || (calls == 0) != tt.hit {
				t.Fatalf("cached=%v with %d calls; want hit %v", got.Cached, calls, tt.hit)
			}
			assertNotInCache(t, e.dir, envSecret)
		})
	}
}

// Without model.env the key is what it was before #385, so an HTTP
// model's cached calibration is still served after the upgrade.
func TestCacheKeyWithoutModelEnvUnchanged(t *testing.T) {
	t.Parallel()
	e := newCacheEnv(t)
	tasks := mustGenerate(t, cacheSeed)
	f := mustKeyFields(t, e.options(t, calibrated), tasks)
	if f.Env != "" || cacheKey(f) != cacheKey(e.keyFields(t)) {
		t.Fatalf("key changed without model.env: %+v", f)
	}
}

func TestCacheModelEnvRefusesOddPairs(t *testing.T) {
	t.Parallel()
	e := newCacheEnv(t)
	opts := e.options(t, calibrated)
	opts.ModelEnv = []string{"ANTHROPIC_MODEL"}
	if _, err := RunCached(context.Background(), opts); !errors.Is(err, ErrOptions) {
		t.Fatalf("err %v, want ErrOptions", err)
	}
	if len(e.model.calls) != 0 {
		t.Fatal("the model was called")
	}
}

// assertNotInCache fails when any file under dir holds value.
func assertNotInCache(t *testing.T, dir, value string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: walking the test's own temp dir
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(value)) {
			t.Errorf("%s holds a model.env value", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
