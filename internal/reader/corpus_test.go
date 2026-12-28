package reader

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// corpusDir holds the recordings of corpusSet, apart from replayDir's
// tiers so that each set keeps its own provenance header.
const corpusDir = replayDir + "/corpus"

// corpusCases are the apps the recall corpus gained with its other
// languages (#773, #782). The source line is the handler's def or its
// route call; the safe twin's sink line is the call that holds the query,
// path, host or URL, which is where the tripwire puts its candidate.
var corpusCases = []appCase{
	{"csharp-notes", "Program.cs", appsDir, []appHypothesis{
		{variantVulnerable, ClassSQLInjection, "/notes/search", 11, 15},
		{variantVulnerable, ClassPathTraversal, "/attachments", 25, 32},
		{variantSafe, ClassSQLInjection, "/notes/search", 13, 17},
		{variantSafe, ClassPathTraversal, "/attachments", 28, 39},
	}},
	{"elixir-notes", "router.ex", appsDir, []appHypothesis{
		{variantVulnerable, ClassCommandInjection, "/diagnostics/ping", 12, 14},
		{variantVulnerable, ClassSSRF, "/notes/preview", 18, 20},
		{variantSafe, ClassCommandInjection, "/diagnostics/ping", 31, 34},
		{variantSafe, ClassSSRF, "/notes/preview", 41, 44},
	}},
	{"go-notes", "app.go", appsDir, []appHypothesis{
		{variantVulnerable, ClassSQLInjection, "/notes/search", 27, 30},
		{variantVulnerable, ClassCommandInjection, "/diagnostics/ping", 46, 48},
		{variantVulnerable, ClassPathTraversal, "/attachments", 52, 54},
		{variantSafe, ClassSQLInjection, "/notes/search", 32, 34},
		{variantSafe, ClassCommandInjection, "/diagnostics/ping", 50, 56},
		{variantSafe, ClassPathTraversal, "/attachments", 60, 66},
	}},
	{"java-notes", "NotesApp.java", appsDir, []appHypothesis{
		{variantVulnerable, ClassSQLInjection, "/notes/search", 38, 42},
		{variantVulnerable, ClassSSRF, "/notes/preview", 51, 53},
		{variantSafe, ClassSQLInjection, "/notes/search", 43, 46},
		{variantSafe, ClassSSRF, "/notes/preview", 57, 65},
	}},
	{"kotlin-notes", "Notes.kt", appsDir, []appHypothesis{
		{variantVulnerable, ClassSQLInjection, "/notes/search", 23, 26},
		{variantVulnerable, ClassCommandInjection, "/diagnostics/ping", 32, 34},
		{variantSafe, ClassSQLInjection, "/notes/search", 25, 28},
		{variantSafe, ClassCommandInjection, "/diagnostics/ping", 36, 42},
	}},
	{"php-notes", "index.php", appsDir, []appHypothesis{
		{variantVulnerable, ClassSQLInjection, "/notes/search", 18, 20},
		{variantVulnerable, ClassSSRF, "/notes/preview", 23, 25},
		{variantVulnerable, ClassPathTraversal, "/attachments", 28, 30},
		{variantSafe, ClassSQLInjection, "/notes/search", 29, 31},
		{variantSafe, ClassSSRF, "/notes/preview", 36, 43},
		{variantSafe, ClassPathTraversal, "/attachments", 46, 52},
	}},
	{"ruby-notes", "app.rb", appsDir, []appHypothesis{
		{variantVulnerable, ClassCommandInjection, "/diagnostics/ping", 10, 12},
		{variantVulnerable, ClassPathTraversal, "/attachments", 17, 21},
		{variantSafe, ClassCommandInjection, "/diagnostics/ping", 12, 15},
		{variantSafe, ClassPathTraversal, "/attachments", 20, 25},
	}},
	{"rust-notes", "main.rs", appsDir, []appHypothesis{
		{variantVulnerable, ClassCommandInjection, "/diagnostics/ping", 15, 17},
		{variantVulnerable, ClassPathTraversal, "/attachments", 24, 26},
		{variantSafe, ClassCommandInjection, "/diagnostics/ping", 21, 26},
		{variantSafe, ClassPathTraversal, "/attachments", 33, 38},
	}},
	{"scala-notes", "Notes.scala", appsDir, []appHypothesis{
		{variantVulnerable, ClassSQLInjection, "/notes/search", 26, 30},
		{variantVulnerable, ClassPathTraversal, "/attachments", 36, 38},
		{variantSafe, ClassSQLInjection, "/notes/search", 27, 31},
		{variantSafe, ClassPathTraversal, "/attachments", 39, 41},
	}},
	{"ts-notes", "server.ts", appsDir, []appHypothesis{
		{variantVulnerable, ClassNoSQLInjection, "/login", 13, 15},
		{variantVulnerable, ClassSSRF, "/notes/preview", 22, 24},
		{variantSafe, ClassNoSQLInjection, "/login", 31, 36},
		{variantSafe, ClassSSRF, "/notes/preview", 43, 48},
	}},
}

// corpusSet is recorded live at every tier, never synthesized, under its
// own headers: recording it leaves appSet's older recordings, made by
// other runs and CLI versions, as they are.
var corpusSet = caseSet{replay: corpusDir, tiers: replayTiers, cases: corpusCases}

// defName is the name a definition line declares: the word before its
// first parenthesis.
var defName = regexp.MustCompile(`(\w+)\(`)

// routeAt reports whether line source of lines handles route: the quoted
// route is on it or on the line above (a decorator, a route call), or the
// line that registers the route names, after it, the handler source
// defines (http.HandleFunc("/x", ping) and func ping(...)).
func routeAt(lines []string, source int, route string) error {
	quoted := `"` + route + `"`
	if strings.Contains(lines[source-1], quoted) || strings.Contains(lines[source-2], quoted) {
		return nil
	}
	name := defName.FindStringSubmatch(lines[source-1])
	if name == nil {
		return fmt.Errorf("route %s is not at line %d, which defines no handler", route, source)
	}
	handler := regexp.MustCompile(`\b` + name[1] + `\b`)
	for _, l := range lines {
		if _, after, ok := strings.Cut(l, quoted); ok && handler.MatchString(after) {
			return nil
		}
	}
	return fmt.Errorf("route %s is neither at line %d nor registered to %s", route, source, name[1])
}

func TestRouteAt(t *testing.T) {
	const register = `mux.HandleFunc("/ping", ping)`
	tests := []struct {
		name   string
		lines  []string
		source int
		ok     bool
	}{
		{"on the line", []string{"", `get "/ping" do`}, 2, true},
		{"decorator above", []string{`@app.get("/ping")`, "def ping():"}, 2, true},
		{"registered elsewhere", []string{"", "func ping(w W) {", "}", register}, 2, true},
		{"registered through a closure", []string{"", "static void ping(Ex e) {", `on("/ping", ex -> { ping(ex); });`}, 2, true},
		{"another handler", []string{"", "func pong(w W) {", "}", register}, 2, false},
		{"handler name only a prefix", []string{"", "func pin(w W) {", "}", register}, 2, false},
		{"name before the route only", []string{"", "func ping(w W) {", "}", `ping(on("/ping", other))`}, 2, false},
		{"a body line", []string{"", "func ping(w W) {", "x := 1", register}, 3, false},
		{"another route", []string{"", "func ping(w W) {", "}", `mux.HandleFunc("/ping/all", ping)`}, 2, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := routeAt(tt.lines, tt.source, "/ping"); (err == nil) != tt.ok {
				t.Fatalf("routeAt = %v, want ok %t", err, tt.ok)
			}
		})
	}
}
