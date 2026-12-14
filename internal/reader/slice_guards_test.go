package reader

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// #581: the nightly bench's safe twins were flagged because their slices
// skipped the check that rejects the input: Go's `if !ok {` after a
// comma-ok lookup, and Ruby's `halt 400 unless ...`. Each row is the shape
// of a bench safe twin or the edge that keeps the pairing narrow.
func TestSlicePicksGuards(t *testing.T) {
	tests := []struct {
		name         string
		src          string
		source, sink int
		want         []int
	}{
		{"go comma-ok guard and its body", `func LinkPreview(w http.ResponseWriter, r *http.Request) {
	target, ok := sites[r.URL.Query().Get("site")]
	if !ok {
		http.Error(w, "unknown site", http.StatusBadRequest)
		return
	}
	resp, err := http.Get(target)
`, 1, 7, []int{7, 1, 2, 4, 3}},
		{"go err guard", `func Fetch(w http.ResponseWriter, r *http.Request) {
	u, err := allow(r.FormValue("u"))
	if err != nil {
		return
	}
	get(u)
`, 1, 6, []int{6, 1, 2, 4, 3}},
		{"guard on a name no target list pairs stays out", `func H(w http.ResponseWriter, r *http.Request) {
	v, ok := m[r.FormValue("k")]
	if done {
		return
	}
	run(v)
`, 1, 6, []int{6, 1, 2}},
		{"single target never pairs, even through a keyword", `function h(q) {
  const id = load(q);
  if (!id) {
    return;
  }
  const user = find(q);
`, 1, 6, []int{6, 1, 2}},
		{"ruby postfix unless", `post '/hook' do
  uri = URI.parse(params['cb'].to_s)
  halt 400 unless ALLOWED.include?(uri.host)
  Net::HTTP.get_response(uri)
end
`, 1, 4, []int{4, 1, 3, 2}},
		{"ruby unless block and its body", `get '/dns' do
  name = params['name']
  unless HOST.match?(name)
    halt 400
  end
  run(name)
`, 1, 6, []int{6, 1, 4, 3, 2}},
		// #651 A1: a reassignment between the target list and the guard
		// owns the guard, which then tests no tracked value.
		{"reassigned ok is not paired", `func Run(w http.ResponseWriter, r *http.Request) {
	cmd, ok := r.FormValue("c"), true
	_, ok = allowed["ls"]
	if !ok {
		return
	}
	exec.Command("sh", "-c", cmd).Run()
`, 1, 7, []int{7, 1, 2}},
		{"reassigned err is not paired", `func F(w http.ResponseWriter, r *http.Request) {
	u, err := url.Parse(r.FormValue("u"))
	err = audit(w)
	if err != nil {
		return
	}
	get(u)
`, 1, 7, []int{7, 1, 2}},
		// #651 T2: the tester's probe, an unrelated write reusing err.
		{"err reused by an unrelated write is not paired", `func F(c string) {
	v, err := build(c)
	_, err = w.Write(nil)
	if err != nil {
		return
	}
	exec(v)
`, 1, 7, []int{7, 1, 2}},
		// An untracked assignment in a guard's header is still a guard.
		{"go guard assigning in its header", `func (s Invoices) Get(w http.ResponseWriter, r *http.Request) {
	if _, ok := r.Context().Value(accountKey).(int64); !ok {
		http.Error(w, "login required", http.StatusUnauthorized)
		return
	}
	err := s.DB.QueryRow("SELECT total FROM invoices WHERE id = $1", r.PathValue("id")).Scan(&total)
`, 1, 6, []int{6, 1, 3, 2}},
		// #651 A3: a receiver's field is not a bare target.
		{"field in a target list is not paired", "def h(self, a):\n    self.debug, b = load(a)\n    if self.debug:\n        abort(400)\n    run(b)\n", 1, 5, []int{5, 1, 2}},
		{"python target list pairs too", "def h(a):\n    b, c = split(a)\n    if not c:\n        abort(400)\n    run(b)\n", 1, 5, []int{5, 1, 2, 4, 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := slicePicks(splitLines(tt.src), tt.source, tt.sink)
			if !reflect.DeepEqual(got.lines, tt.want) || got.partial {
				t.Fatalf("slicePicks = %v, partial %v; want %v, false", got.lines, got.partial, tt.want)
			}
		})
	}
}

// A hostile file of guards before a target list cannot make the walk hold
// or show more than maxHeldGuards of them: the nearest to the sink win.
func TestHeldGuardsAreCapped(t *testing.T) {
	const guards = 50
	src := "func H(a string) {\n\tv, ok := m[a]\n" + strings.Repeat("\tif ok { x() }\n", guards) + "\trun(v)\n"
	sink := guards + 3
	got := slicePicks(splitLines(src), 1, sink).lines
	want := []int{sink, 1, 2}
	for n := sink - 1; n > sink-1-maxHeldGuards; n-- {
		want = append(want, n)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("slicePicks = %v, want %v", got, want)
	}
}

func TestIsGuard(t *testing.T) {
	tests := []struct {
		line string
		want bool
	}{
		{"    if bad(a):", true},
		{"  unless ok?(x)", true},
		{"  halt 400 unless ALLOWED.include?(x)", true},
		{"  return 'unless'", false},
		{"  run(unlessly)", false},
		{"  x = a if c else b", false},
	}
	for _, tt := range tests {
		if got := isGuard(tt.line); got != tt.want {
			t.Errorf("isGuard(%q) = %v, want %v", tt.line, got, tt.want)
		}
	}
}

func TestBareTargets(t *testing.T) {
	tests := []struct {
		lhs  string
		want []string
	}{
		{"target, ok :", []string{"target", "ok"}},
		{"self.debug, b ", []string{"b"}},
		{"obj.a, err ", []string{"err"}},
		{"var a, ok ", []string{"a", "ok"}},
		{"const { id, user } ", []string{"id", "user"}},
		{"let x ", []string{"x"}},
		{"if _, ok :", []string{"_", "ok"}},
		{"d[k], ok ", []string{"d", "ok"}},
		{"", nil},
	}
	for _, tt := range tests {
		if got := bareTargets(tt.lhs); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("bareTargets(%q) = %q, want %q", tt.lhs, got, tt.want)
		}
	}
}

// heldGuardsWorstCase is the documented worst case of the guard pairing
// (#651 A2, threat model R12): maxHeldGuards guards of 4 KiB each between
// the sink and a 64 KiB walk of target lists that each pair a name. The
// guards' names are read once when held, so the walk stays linear in the
// bytes it scans.
func heldGuardsWorstCase(keyword string) ([]string, int) {
	guard := "\t" + keyword + " " + strings.Repeat("x && ", 4<<10/5) + "x {"
	src := "func H(v string) {\n" + strings.Repeat("\tv, q = v\n", 6000) + strings.Repeat(guard+"\n", maxHeldGuards) + "\trun(v)\n"
	lines := splitLines(src)
	return lines, len(lines)
}

// fastestWalk is the shortest of a few timed walks, so a busy machine
// slows the comparison less.
func fastestWalk(lines []string, sink int) time.Duration {
	best := time.Duration(1<<63 - 1)
	for range 5 {
		start := time.Now()
		reaching(lines, 1, sink, nil)
		best = min(best, time.Since(start))
	}
	return best
}

// #651 T1: the worst case costs about what the same bytes cost without
// guards. Rereading the held lines on every target list cost about 1000
// times more; the bound leaves room for a noisy runner, not for that.
func TestHeldGuardsWalkIsLinear(t *testing.T) {
	held, sink := heldGuardsWorstCase("if")
	plain, _ := heldGuardsWorstCase("go")
	worst, base := fastestWalk(held, sink), fastestWalk(plain, sink)
	if worst > 20*base+20*time.Millisecond {
		t.Fatalf("walk with %d held guards took %v, %v without: not linear", maxHeldGuards, worst, base)
	}
}

func BenchmarkReachingHeldGuards(b *testing.B) {
	lines, sink := heldGuardsWorstCase("if")
	b.ReportAllocs()
	for b.Loop() {
		reaching(lines, 1, sink, nil)
	}
}
