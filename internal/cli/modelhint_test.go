package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/calibrate"
	"github.com/Ludocius/creep/internal/exitcode"
)

// With no model set, every command that needs one exits 2 and tells a
// first-time user which file to write, what to write in it and that
// `creep init` exists (#462). A live bench runs only HTTP contracts, so it
// never suggests a preset. A half-set HTTP model names the missing key and
// suggests no preset. The message holds nothing from the repository.
func TestNoModelHint(t *testing.T) {
	const (
		preset   = "\nmodel:\n  preset: claude-code\n"
		http     = "\nmodel:\n  contract: openai\n  endpoint: http://127.0.0.1:11434/v1\n  name: "
		hintLine = " (YAML file content, not a shell command)"
	)
	tests := []struct {
		name    string
		args    []string
		user    string // the user config file, empty for none
		want    []string
		notWant []string
	}{
		{"scan", []string{"scan"}, "", []string{"creep scan: " + errNoModel.Error(), preset, `"creep init"`}, []string{"contract:"}},
		{"doctor", []string{"doctor"}, "", []string{"creep doctor: " + errNoModel.Error(), preset, `"creep init"`}, []string{"contract:"}},
		{"bench live", []string{"bench"}, "", []string{"creep bench: " + errNoHTTPModel.Error(), http, `"creep init"`}, []string{"preset:"}},
		{"endpoint only", []string{"scan"}, "model:\n  contract: openai\n  endpoint: http://127.0.0.1:11434/v1\n",
			[]string{"creep scan: model.name must be set: model.endpoint is set without it"}, []string{"preset", hintLine}},
		{"name only", []string{"doctor"}, "model:\n  contract: openai\n  name: qwen2.5-coder:1.5b\n",
			[]string{"creep doctor: model.endpoint must be set: model.name is set without it"}, []string{"preset", hintLine}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scanRepo(t, map[string]string{"marker-462.py": "@flask"}, "")
			repo, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv(policyEnv, "")
			want := tt.want
			if tt.user == "" {
				want = append(want, filepath.Join(home, ".creep", "config.yaml")+hintLine)
			} else {
				mustMkdir(t, filepath.Join(home, ".creep"))
				mustWrite(t, filepath.Join(home, ".creep", "config.yaml"), tt.user)
			}
			code, out, errOut := runScanWith(fakeDeps(&fakeModel{}, calibrate.TierM), tt.args...)
			if code != exitcode.ConfigError || out != "" {
				t.Fatalf("exit %d, stdout %q, stderr %q; want 2 and no stdout", code, out, errOut)
			}
			for _, w := range want {
				if !strings.Contains(errOut, w) {
					t.Errorf("stderr lacks %q:\n%s", w, errOut)
				}
			}
			for _, bad := range append([]string{repo, "marker-462"}, tt.notWant...) {
				if strings.Contains(errOut, bad) {
					t.Errorf("stderr holds %q:\n%s", bad, errOut)
				}
			}
		})
	}
}

// --config replaces the user file, so a --config file without a model gets
// a hint that names it, even when the user file sets a model (#514).
// Without --config the hint is unchanged; without a home directory it names
// --config and CREEP_POLICY.
func TestNoModelHintConfigFile(t *testing.T) {
	const (
		userModel  = "model:\n  preset: claude-code\n"
		userBudget = "budget:\n  max_calls: 5\n"
	)
	tests := []struct {
		name    string
		args    []string
		user    string // the user file
		config  bool   // pass a budget-only --config file
		noHome  bool
		want    string // %s is the --config file, %u the user file
		notWant []string
	}{
		{"scan with --config", []string{"scan"}, userModel, true, false, "Write it in the --config file %s, which replaces the user config file and ./creep.yaml, so neither is read (YAML file content", []string{"%u"}},
		{"doctor with --config", []string{"doctor"}, userModel, true, false, "Write it in the --config file %s, which replaces", []string{"%u"}},
		{"live bench with --config", []string{"bench"}, userModel, true, false, "Write it in the --config file %s, which replaces", []string{"%u", "preset:"}},
		{"scan without --config", []string{"scan"}, userBudget, false, false, "Write it in the user config file %u (YAML", []string{"--config file"}},
		{"no home directory", []string{"scan"}, userModel, false, true, "Write it in " + noHomeTarget, []string{"--config file"}},
		{"--config without a home directory", []string{"scan"}, userModel, true, true, "Write it in the --config file %s, which replaces", []string{noHomeTarget}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			scanRepo(t, map[string]string{"marker-514.py": "@flask"}, "")
			writeUserConfig(t, tt.user)
			user := filepath.Join(os.Getenv("HOME"), filepath.FromSlash(userConfig))
			cfg := writeOutside(t, "budget-only.yaml", "budget:\n  max_calls: 10\n")
			t.Setenv(policyEnv, "")
			if tt.noHome {
				t.Setenv("HOME", "")
				t.Setenv("USERPROFILE", "")
			}
			args := tt.args
			if tt.config {
				args = append(slices.Clone(args), "--config", cfg)
			}
			code, out, errOut := runScanWith(fakeDeps(&fakeModel{}, calibrate.TierM), args...)
			if code != exitcode.ConfigError || out != "" {
				t.Fatalf("exit %d, stdout %q, stderr %q; want 2 and no stdout", code, out, errOut)
			}
			fill := strings.NewReplacer("%s", cfg, "%u", user)
			if want := fill.Replace(tt.want); !strings.Contains(errOut, want) {
				t.Errorf("stderr lacks %q:\n%s", want, errOut)
			}
			for _, bad := range append([]string{"marker-514"}, tt.notWant...) {
				if bad = fill.Replace(bad); strings.Contains(errOut, bad) {
					t.Errorf("stderr holds %q:\n%s", bad, errOut)
				}
			}
		})
	}
}

// The path comes from the environment, so it is escaped like every printed
// error. With no home directory the loader reads no user file, so the hint
// names --config and CREEP_POLICY instead.
func TestModelHintPath(t *testing.T) {
	tests := []struct {
		name       string
		home       string
		configPath string // --config, empty for none
		want       string
		notWant    string
	}{
		{"escape sequence in home", "\x1b[31mred", "", `\x1b[31mred`, "\x1b"},
		{"bidi rune in home", "a\u202eb", "", `a\u202eb`, "\u202e"},
		{"no home directory", "", "", "Write it in a file passed with --config or named by CREEP_POLICY", "config.yaml"},
		{"escape sequence in --config", "home", "ci\x1b[2J.yaml", `the --config file ci\x1b[2J.yaml, which replaces`, "\x1b"},
		{"bidi rune in --config", "home", "ci\u202e.yaml", `the --config file ci\u202e.yaml, which replaces`, "\u202e"},
		{"newline in --config", "home", "ci\nWrite it in x.yaml", `ci\x0aWrite it in x.yaml`, "\nWrite it in x.yaml"},
		{"--config without a home directory", "", "ci.yaml", "Write it in the --config file ci.yaml, which replaces", "CREEP_POLICY (there"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := tt.home
			if home != "" {
				home = filepath.Join(t.TempDir(), home)
			}
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			var b bytes.Buffer
			printError(&b, "creep scan", withConfigFile(errNoModel, tt.configPath))
			got := b.String()
			if !strings.Contains(got, tt.want) || strings.Contains(got, tt.notWant) {
				t.Fatalf("hint %q: want %q and no %q", got, tt.want, tt.notWant)
			}
		})
	}
}

// Only errNoModel, wrapped or not, carries the hint; other errors stay on
// one line.
func TestPrintErrorHintOnlyForNoModel(t *testing.T) {
	tests := []struct {
		name string
		err  error
		hint bool
	}{
		{"no model", errNoModel, true},
		{"wrapped no model", fmt.Errorf("resume: %w", errNoModel), true},
		{"no model with --config", withConfigFile(errNoModel, "ci.yaml"), true},
		{"no HTTP model for a live bench", errNoHTTPModel, false},
		{"command model without run", errors.New("model.run must be set for contract command"), false},
		{"other error with --config", withConfigFile(errors.New("model.name must be set"), "ci.yaml"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b bytes.Buffer
			printError(&b, "creep scan", tt.err)
			if got := strings.Contains(b.String(), "preset: claude-code"); got != tt.hint {
				t.Fatalf("hint printed %v, want %v: %q", got, tt.hint, b.String())
			}
		})
	}
}
