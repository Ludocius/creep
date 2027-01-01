package discover

import (
	"strings"
	"testing"
)

// #826: over the shipped table, a call with no argument and a longer type
// name lose their kind only where nothing on the line, its receiver
// included, can carry a value to the sink.
func TestTripwireEndBoundary(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, text string
		kind       SinkKind
		want       bool
	}{
		// The issue's noise.
		{"regex loop", "while (matcher.find()) {", SinkNoSQL, false},
		{"regex in a call", `check(matcher.find(), "no key");`, SinkNoSQL, false},
		{"regex ternary", "return matcher.find() ? a : b;", SinkNoSQL, false},
		{"regex and", "return a.find() && b.find();", SinkNoSQL, false},
		{"blanks inside", "while (matcher.find( \t)) {", SinkNoSQL, false},
		{"open statement", "this.data.open();", SinkFile, false},
		{"open statement, blank before ;", "this.data.open () ;", SinkFile, false},
		{"open declaration", "void open() throws IOException {", SinkFile, false},
		{"exception type", "catch (HttpClientErrorException ex) {", SinkHTTPClient, false},
		{"class declaration", "class HttpClientHolder {", SinkHTTPClient, false},
		{"builder type", "void customize(HttpClientBuilder builder, int n);", SinkHTTPClient, false},
		{"rest builder type", "private final RestTemplateBuilder builder;", SinkHTTPClient, false},
		{"class literal", "@Import(WebClientConfig.class)", SinkHTTPClient, false},
		{"longer name at the end", "HttpURLConnectionFactory", SinkHTTPClient, false},
		{"name inside a longer one", "new MyHttpClient2(url)", SinkHTTPClient, false},
		// An argument, wherever it is written.
		{"find object", "db.users.find({ name: req.query.name })", SinkNoSQL, true},
		{"find name", "users.find(filter)", SinkNoSQL, true},
		{"find next line", "users.find(\n  filter)", SinkNoSQL, true},
		{"find next line CRLF", "users.find(\r\n  filter)", SinkNoSQL, true},
		{"find comment first", "users.find(/* all */ filter)", SinkNoSQL, true},
		{"find comment then next line", "users.find( // by name\n  filter)", SinkNoSQL, true},
		{"find then a comment", "users.find(filter) // by name", SinkNoSQL, true},
		{"empty then full", "m.find(); users.find(filter)", SinkNoSQL, true},
		{"open name", "open(path)", SinkFile, true},
		{"open next line", "open(\n  path)", SinkFile, true},
		{"open next line CRLF", "open( \r\n  path)", SinkFile, true},
		{"open then a comment", "f = open(path)  # user file", SinkFile, true},
		{"open then blanks", "open (path) \t ;", SinkFile, true},
		{"open cut by the end", "open(", SinkFile, true},
		// No argument, but the receiver carries the value.
		{"path with", "with target.open() as f:", SinkFile, true},
		{"path assigned", "f = target.open()", SinkFile, true},
		{"path assigned, comment", "f = target.open()  # user file", SinkFile, true},
		{"path passed", "data = json.load(target.open())", SinkFile, true},
		{"path chained", "data = target.open( ).read()", SinkFile, true},
		{"find chained", "coll.find().filter(Document.parse(q))", SinkNoSQL, true},
		{"find chained below", "User.find()\n  .or([{ name: req.query.name }])", SinkNoSQL, true},
		{"find chained below CRLF", "User.find()\r\n  .or(q)", SinkNoSQL, true},
		{"find chained under a comment", "User.find() // all\n  .or(q)", SinkNoSQL, true},
		{"find chained after a backslash", "coll.find() \\\n  .where(code)", SinkNoSQL, true},
		{"find optional chain", "coll.find()?.filter(q)", SinkNoSQL, true},
		// Type names, whole or called.
		{"new client", "new HttpClient()", SinkHTTPClient, true},
		{"client at the end", "HttpClient", SinkHTTPClient, true},
		{"client then a comment", "HttpClient/* jdk */ c;", SinkHTTPClient, true},
		{"nested type", "void f(WebClient.Builder b)", SinkHTTPClient, true},
		{"constant", "if (code == HttpURLConnection.HTTP_OK) {", SinkHTTPClient, true},
		{"generic", "Supplier<RestTemplate> s", SinkHTTPClient, true},
		{"ok client", "OkHttpClient c", SinkHTTPClient, true},
		{"static factory", "c = HttpClients.createDefault();", SinkHTTPClient, true},
		{"static factory below", "c = HttpClients\n    .custom()", SinkHTTPClient, true},
		{"static helper", "return HttpClientUtil.get(url);", SinkHTTPClient, true},
		{"scoped helper", "return HttpClientHelper::get($url);", SinkHTTPClient, true},
		{"builder made", "c = HttpClientBuilder.create().build();", SinkHTTPClient, true},
		{"rest builder made", "t = new RestTemplateBuilder().rootUri(url).build();", SinkHTTPClient, true},
		{"wrapper made", "new WebClientAdapter (url)", SinkHTTPClient, true},
		{"longer then whole", "HttpClientHolder h = of(new HttpClient());", SinkHTTPClient, true},
		// Not droppable: on an HTTP client this line is an SSRF sink.
		{"execute request", "return execute(new HttpGet(uri));", SinkSQL, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			hits, _ := tripwire(rows, []byte(tt.text))
			if got := containsHit(hits, 1, tt.kind); got != tt.want {
				t.Errorf("%q gives %+v; %s hit = %v, want %v", tt.text, hits, tt.kind, got, tt.want)
			}
		})
	}
}

// A file cut anywhere inside an empty call or a longer name is read to
// its last byte and no further.
func TestTripwireEndBoundaryCut(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join([]string{"a.find( )?.b", "a.open() ;", "HttpClientX.get (u)", "HttpClientX::y"}, "\n")
	for i := range len(text) + 1 {
		tripwire(rows, []byte(text[:i]))
	}
}
