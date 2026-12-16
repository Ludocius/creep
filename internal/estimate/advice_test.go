package estimate

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Ludocius/creep/internal/config"
)

// Acceptance (#473): a need just under or at a limit prints nothing, one
// over it names the key, the least value that fits and the current one,
// where to set it, and the subdirectory option.
func TestFitAdvice(t *testing.T) {
	limits := config.Budget{MaxCalls: 500, MaxTokens: 2_000_000, MaxSeconds: 7200}
	fits := Fit{Calls: 499, Tokens: 1_999_999, Seconds: 7199}
	tests := []struct {
		name    string
		fit     Fit
		limits  config.Budget
		want    []string // empty: no advice
		absent  []string
		project map[string]bool // keys the repository's creep.yaml set
	}{
		{"every need just under", fits, limits, nil, nil, nil},
		{"every need at its limit", Fit{Calls: 500, Tokens: 2_000_000, Seconds: 7200}, limits, nil, nil, nil},
		{"calls over", Fit{Calls: 501, Tokens: 1, Seconds: 1}, limits, []string{"budget.max_calls: 501 (now 500)"}, []string{"budget.max_tokens", "budget.max_seconds"}, nil},
		{"tokens over", Fit{Calls: 1, Tokens: 2_000_001, Seconds: 1}, limits, []string{"budget.max_tokens: 2000001 (now 2000000)"}, []string{"budget.max_calls", "budget.max_seconds"}, nil},
		{"seconds over", Fit{Calls: 1, Tokens: 1, Seconds: 7201}, limits, []string{"budget.max_seconds: 7201 at 5s per call (now 7200)"}, []string{"budget.max_calls", "budget.max_tokens", "past its maximum"}, nil},
		{"seconds past the largest deadline", Fit{Calls: 1, Tokens: 1, Seconds: config.MaxScanSeconds + 1}, limits, []string{fmt.Sprintf("past its maximum %d, so scan less", config.MaxScanSeconds)}, nil, nil},
		{"seconds at the largest deadline", Fit{Seconds: config.MaxScanSeconds}, config.Budget{MaxSeconds: config.MaxScanSeconds - 1}, []string{fmt.Sprintf("budget.max_seconds: %d at", config.MaxScanSeconds)}, []string{"past its maximum"}, nil},
		{"all three over", Fit{Calls: 1310, Tokens: 12_500_000, Seconds: 7300}, limits, []string{"budget.max_calls: 1310", "budget.max_tokens: 12500000", "budget.max_seconds: 7300"}, nil, nil},
		{"over a key creep.yaml lowered", Fit{Calls: 501, Tokens: 2_000_001}, limits, []string{"the repository's creep.yaml lowered budget.max_calls, so neither the user file nor the policy's defaults raise it", "raise it in that creep.yaml, or pass --config <file>"}, []string{"lowered budget.max_calls and budget.max_tokens", "budget.max_seconds"}, map[string]bool{config.KeyMaxCalls: true}},
		{"creep.yaml lowered a key that fits", Fit{Tokens: 2_000_001}, limits, []string{"budget.max_tokens: 2000001"}, []string{"creep.yaml lowered"}, map[string]bool{config.KeyMaxCalls: true, config.KeyMaxSeconds: true}},
		{"unset limits cap nothing", Fit{Calls: 1 << 20, Tokens: 1 << 30, Seconds: 1 << 20}, config.Budget{}, nil, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := strings.Join(FitAdvice(tt.fit, Limits{Budget: tt.limits, FromProject: tt.project}), "\n")
			if len(tt.want) == 0 {
				if got != "" {
					t.Fatalf("advice %q, want none", got)
				}
				return
			}
			for _, want := range append(tt.want, "to finish, set at least", "~/.creep/config.yaml) or the policy", "creep.yaml can only lower them", "lower bounds", "run creep from a subdirectory", "--changed") {
				if !strings.Contains(got, want) {
					t.Errorf("advice lacks %q:\n%s", want, got)
				}
			}
			for _, absent := range tt.absent {
				if strings.Contains(got, absent) {
					t.Errorf("advice names %q:\n%s", absent, got)
				}
			}
		})
	}
}

// Acceptance (#577): tier L's full-depth advice is formatted as the "to
// finish" advice: only the keys whose need passes their set limit, each
// with its value now, budget.max_seconds when the deadline would cut the
// calls, where to set them and, for a key creep.yaml lowered, how to raise
// it. A need equal to its limit fits; an unset limit caps nothing.
func TestDepthAdvice(t *testing.T) {
	where := "in your user file (~/.creep/config.yaml) or the policy; the repository's creep.yaml can only lower them"
	b := config.Budget{MaxCalls: 500, MaxTokens: 700000, MaxSeconds: 7200}
	tests := []struct {
		name    string
		fit     Fit
		budget  config.Budget
		project map[string]bool
		want    []string // substrings of the first line; nil: no advice
		notWant []string
		note    bool // a second line names the keys creep.yaml lowered
	}{
		{"tokens only", Fit{Calls: 300, Tokens: 900000, Seconds: 1500}, b, nil,
			[]string{"budget.max_tokens: 900000 (now 700000)", where}, []string{config.KeyMaxCalls, config.KeyMaxSeconds}, false},
		{"calls at the limit fit", Fit{Calls: 500, Tokens: 900000, Seconds: 2500}, b, nil,
			[]string{"budget.max_tokens: 900000 (now 700000)"}, []string{config.KeyMaxCalls}, false},
		{"every key", Fit{Calls: 1600, Tokens: 900000, Seconds: 8000}, b, nil,
			[]string{"budget.max_calls: 1600 (now 500), budget.max_tokens: 900000 (now 700000), budget.max_seconds: 8000 at 5s per call (now 7200)"}, nil, false},
		{"deadline past its maximum", Fit{Calls: 400, Tokens: 1, Seconds: config.MaxScanSeconds + 5}, b, nil,
			[]string{"past its maximum 86400, so scan less (now 7200)"}, []string{config.KeyMaxCalls, config.KeyMaxTokens}, false},
		{"unset limits cap nothing", Fit{Calls: 1600, Tokens: 900000, Seconds: 8000}, config.Budget{MaxTokens: 700000}, nil,
			[]string{"budget.max_tokens: 900000 (now 700000)"}, []string{config.KeyMaxCalls, config.KeyMaxSeconds}, false},
		{"lowered by creep.yaml", Fit{Calls: 300, Tokens: 900000, Seconds: 1500}, b, map[string]bool{config.KeyMaxTokens: true, config.KeyMaxCalls: true},
			[]string{"budget.max_tokens: 900000 (now 700000)"}, nil, true},
		{"everything fits", Fit{Calls: 500, Tokens: 700000, Seconds: 7200}, b, nil, nil, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := DepthAdvice(tt.fit, Limits{Budget: tt.budget, FromProject: tt.project})
			if tt.want == nil {
				if got != nil {
					t.Fatalf("advice when every limit fits: %q", got)
				}
				return
			}
			if len(got) == 0 || !strings.HasPrefix(got[0], "to read every sink at tier L's own prompt and slice (#545), set at least ") {
				t.Fatalf("advice %q", got)
			}
			for _, w := range tt.want {
				if !strings.Contains(got[0], w) {
					t.Errorf("advice lacks %q: %s", w, got[0])
				}
			}
			for _, w := range tt.notWant {
				if strings.Contains(got[0], w) {
					t.Errorf("advice names %s, which needs no raise: %s", w, got[0])
				}
			}
			if strings.Contains(strings.Join(got, "\n"), "stops early") || strings.Contains(strings.Join(got, "\n"), "scan less: run creep") {
				t.Errorf("depth advice says the run stops, which it does not: %q", got)
			}
			if hasNote := len(got) == 2 && strings.Contains(got[1], "the repository's creep.yaml lowered budget.max_tokens,"); hasNote != tt.note || len(got) > 2 {
				t.Errorf("creep.yaml note %v, want %v: %q", hasNote, tt.note, got)
			}
		})
	}
}

// NewLimits asks config by config's own key names (v0.11 review A7): each
// key a project creep.yaml lowered is marked and named in the note, and a
// key only the user file set is not, so a renamed key cannot leave the
// note silently empty.
func TestNewLimitsFromProject(t *testing.T) {
	user := &config.File{Name: "user", Data: []byte("budget:\n  max_calls: 400\n")}
	keys := []string{config.KeyMaxCalls, config.KeyMaxTokens, config.KeyMaxSeconds}
	tests := []struct {
		name    string
		project string
		want    []string // keys creep.yaml lowered
	}{
		{"no project file", "", nil},
		{"creep.yaml sets another key", "calibration:\n  cache_days: 7\n", nil},
		{"max_calls lowered", "budget:\n  max_calls: 10\n", []string{config.KeyMaxCalls}},
		{"max_tokens lowered", "budget:\n  max_tokens: 1000\n", []string{config.KeyMaxTokens}},
		{"max_seconds lowered", "budget:\n  max_seconds: 600\n", []string{config.KeyMaxSeconds}},
		{"every key lowered", "budget:\n  max_calls: 10\n  max_tokens: 1000\n  max_seconds: 600\n", keys},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := config.Inputs{User: user}
			if tt.project != "" {
				in.Project = &config.File{Name: "creep.yaml", Data: []byte(tt.project)}
			}
			r, err := config.Load(in)
			if err != nil {
				t.Fatal(err)
			}
			l := NewLimits(r)
			for _, k := range keys {
				if want := slices.Contains(tt.want, k); l.FromProject[k] != want {
					t.Errorf("FromProject[%s] = %v, want %v", k, l.FromProject[k], want)
				}
			}
			note := l.ProjectNote(keys)
			if (note != "") != (len(tt.want) > 0) || !strings.Contains(note, strings.Join(tt.want, " and ")) {
				t.Errorf("ProjectNote = %q, want it to name %v", note, tt.want)
			}
		})
	}
}
