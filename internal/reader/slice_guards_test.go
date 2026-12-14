package reader

import (
	"reflect"
	"strings"
	"testing"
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
