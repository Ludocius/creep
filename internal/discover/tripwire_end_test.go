package discover

import (
	"strings"
	"testing"
)

// #826: over the shipped table, a call with no argument and a longer type
// name lose their kind, except in the shapes that can carry a value to
// the sink. The last cases pin what is given up all the same: the gaps
// ADR 0017 amendment #826 lists.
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
		{"find chained under a hash comment", "coll.find()  # all\n  .where(code)", SinkNoSQL, true},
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
		{"factory, dot above", "c := HttpClientFactory.\n\tNew(url)", SinkHTTPClient, true},
		{"factory, dot above CRLF", "c := HttpClientFactory. \r\n\tNew(url)", SinkHTTPClient, true},
		{"factory, dot and comment above", "c := HttpClientFactory. // pooled\n\tNew(url)", SinkHTTPClient, true},
		{"static factory under a comment", "c = HttpClients\n    // pooled\n    .custom()", SinkHTTPClient, true},
		{"static factory under two comments", "c = HttpClients // a\n    // b\n    .custom()", SinkHTTPClient, true},
		{"static factory under a hash comment", "c = (HttpClients\n  # pooled\n  .custom())", SinkHTTPClient, true},
		{"static factory under a block comment", "c = HttpClientHelper /* a\n  */ .get(url)", SinkHTTPClient, true},
		{"factory, comment before the dot", "c := HttpClientFactory /* x */ .\n\tNew(url)", SinkHTTPClient, true},
		{"factory, comment after the dot", "c := HttpClientFactory. /* x */ /* y */\n\tNew(url)", SinkHTTPClient, true},
		{"field with a comment above a comment", "HttpClientHolder /* x */ h;\n// next", SinkHTTPClient, false},
		{"optional call, dot above", "await HttpClientInstance?.\n\tGetAsync(url)", SinkHTTPClient, true},
		{"asserted call, dot above", "HttpClientHolder!!.\n\tget(url)", SinkHTTPClient, true},
		{"parenthesized, dot above", "(HttpClientHelper).\n\tget(url)", SinkHTTPClient, true},
		{"type argument below the dot", "HttpClientHelper.\n\t<User>get(url)", SinkHTTPClient, true},
		{"dollar name below the dot", "HttpClientHelper.\n\t$get(url)", SinkHTTPClient, true},
		{"dot and hash comment above", "HttpClientHelper. # a\n  get(url)", SinkHTTPClient, true},
		{"dot and backslash above", "HttpClientHelper.\\\n  get(url)", SinkHTTPClient, true},
		{"Kotlin declaration above another", "val h: HttpClientHolder\nval x = 1", SinkHTTPClient, false},
		{"parameter list above a comment", "void f(HttpClientHolder)\n// next", SinkHTTPClient, false},
		{"comment after the dot, then code", "HttpClientHolder. /* x */ h;\nint x;", SinkHTTPClient, false},
		{"prose, dot at the line end", " * Uses the HttpClientHolder.\n * It is closed.", SinkHTTPClient, false},
		{"prose, name at the line end", " * Uses the HttpClientHolder\n * of the caller.", SinkHTTPClient, false},
		{"field above a comment", "HttpClientHolder h;\n// next", SinkHTTPClient, false},
		{"import above a comment", "import a.HttpClientHolder;\n/** Doc. */", SinkHTTPClient, false},
		{"body opens with a comment", "class HttpClientHolder {\n  // state", SinkHTTPClient, false},
		{"static helper", "return HttpClientUtil.get(url);", SinkHTTPClient, true},
		{"scoped helper", "return HttpClientHelper::get($url);", SinkHTTPClient, true},
		{"builder made", "c = HttpClientBuilder.create().build();", SinkHTTPClient, true},
		{"rest builder made", "t = new RestTemplateBuilder().rootUri(url).build();", SinkHTTPClient, true},
		{"wrapper made", "new WebClientAdapter (url)", SinkHTTPClient, true},
		{"longer then whole", "HttpClientHolder h = of(new HttpClient());", SinkHTTPClient, true},
		{"dart request", "final HttpClientRequest request = await client.getUrl(uri);", SinkHTTPClient, true},
		{"dart request callback", "client.getUrl(uri).then((HttpClientRequest r) => r.close());", SinkHTTPClient, true},
		{"vertx request", "HttpClientRequest req = client.request(GET, url);", SinkHTTPClient, true},
		{"response set", "WebClientResponse r = webClient.get().uri(url).send();", SinkHTTPClient, true},
		{"response set below", "HttpClientResponse r =\n  client.send(url);", SinkHTTPClient, true},
		{"nullable response", "HttpClientResponse? r = await send(url);", SinkHTTPClient, true},
		{"wrapped response", "Future<HttpClientResponse> r = client.send(url);", SinkHTTPClient, true},
		{"response array", "HttpClientResponse[] r = sendAll(urls);", SinkHTTPClient, true},
		{"kotlin response", "val r: HttpClientResponse = client.send(url)", SinkHTTPClient, true},
		{"field of a helper", "return HttpClientUtils.INSTANCE.get(url);", SinkHTTPClient, true},
		{"kotlin singleton", "OkHttpClientProvider.client?.newCall(request)", SinkHTTPClient, true},
		{"generic member", "var c = HttpClientFactory.Create<T>(url);", SinkHTTPClient, true},
		{"dotnet extension", "return HttpClientJsonExtensions.GetFromJsonAsync<T>(c, url);", SinkHTTPClient, true},
		{"generic constructor", "return new HttpClientPool<T>(url);", SinkHTTPClient, true},
		{"member then generic call", "return HttpClientHelper.GetAsync<User>(url);", SinkHTTPClient, true},
		{"static field", "return RestTemplateHolder.INSTANCE.getForObject(url, String.class);", SinkHTTPClient, true},
		{"static property", "var c = HttpClientFactory.Instance.CreateClient(url);", SinkHTTPClient, true},
		{"optional helper", "HttpClientHelper?.get(url)", SinkHTTPClient, true},
		{"asserted helper", "HttpClientHelper!!.get(url)", SinkHTTPClient, true},
		{"comment before the member", "HttpClientBuilder /* c */ .create()", SinkHTTPClient, true},
		{"call without parentheses", "HttpClientHelper.get url", SinkHTTPClient, true},
		{"object initializer", "new HttpClientWrapper { BaseAddress = new Uri(url) }", SinkHTTPClient, true},
		{"go literal", "c := HttpClientConfig{BaseURL: url}", SinkHTTPClient, true},
		{"go literal passed", "return &HttpClientConfig{BaseURL: url}", SinkHTTPClient, true},
		{"rust literal", "HttpClientConfig { url }", SinkHTTPClient, true},
		{"index", "HttpClientPool[url]", SinkHTTPClient, true},
		{"empty class", "class HttpClientHolder {}", SinkHTTPClient, false},
		{"class then a comment", "class HttpClientHolder { // holds one", SinkHTTPClient, false},
		{"class CRLF", "class HttpClientHolder { \r\n  x", SinkHTTPClient, false},
		{"array field", "HttpClientHolder[] pool;", SinkHTTPClient, false},
		{"javadoc tags", "* {@link HttpClientHolder} and {@link Other}", SinkHTTPClient, false},
		{"generic field", "List<HttpClientPool<T>> p;", SinkHTTPClient, true},
		{"optional chain below", "HttpClientHelper\n  ?.get(url)", SinkHTTPClient, true},
		{"asserted chain below", "HttpClientHelper\n  !!.get(url)", SinkHTTPClient, true},
		{"scope below", "HttpClientHelper\n  ::get(url)", SinkHTTPClient, true},
		{"arguments below", "new HttpClientPool\n  (url)", SinkHTTPClient, true},
		{"cast", "return (HttpClientResponse) client.send(url);", SinkHTTPClient, true},
		{"parameter then a call", "send(url, (HttpClientResponse r) -> read(r));", SinkHTTPClient, true},
		{"deep member path", "HttpClientX.a.b.c.d.e.f.g.h.get(url)", SinkHTTPClient, true},
		{"rest longer than the window", "HttpClientX" + strings.Repeat(" ", maxNameTail) + ".get(url)", SinkHTTPClient, true},
		{"assigned on the next line", "HttpClientResponse r\n    = client.send(url);", SinkHTTPClient, true},
		{"find not null", "coll.find()!!.filter(q)", SinkNoSQL, true},
		{"find compared", "if (m.find() != x) {", SinkNoSQL, false},
		// An empty open() is dropped only as a whole statement.
		{"open assigned", "InputStream in = entry.open();", SinkFile, true},
		{"open returned", "return entry.open();", SinkFile, true},
		{"python with ;", "f = p.open(); data = f.read()", SinkFile, true},
		{"open on a call", "entry(path).open();", SinkFile, true},
		{"open in a block", "if (x) { this.data.open(); }", SinkFile, false},
		{"php open assigned", "$f = $file->open();", SinkFile, true},
		{"php open returned", "return $this->file->open();", SinkFile, true},
		{"c++ open chained", "file->open()->read();", SinkFile, true},
		{"scoped open used", "let f = Store::open()?;", SinkFile, true},
		{"php open statement", "$this->file->open();", SinkFile, false},
		{"scoped open statement", "db::Store::open();", SinkFile, false},
		{"js receiver with a $", "$modal.open();", SinkFile, true},
		{"open after a block", "} data.open();", SinkFile, false},
		{"open after a statement", "x = 1; data.open();", SinkFile, false},
		// Given up.
		{"gap: bare open", "f = open()", SinkFile, false},
		{"gap: cursor iterated", "for u in coll.find():", SinkNoSQL, false},
		{"gap: cursor kept", "q = coll.find()", SinkNoSQL, false},
		{"gap: cursor in parentheses", "(coll.find()).filter(q)", SinkNoSQL, false},
		{"gap: infix chain", "coll.find() filter q", SinkNoSQL, false},
		{"gap: literal below", "return HttpClientConfig{\n  BaseURL: url}", SinkHTTPClient, false},
		{"gap: type after the request", "client.send(url).then((HttpClientResponse r) {", SinkHTTPClient, false},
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

// An empty open() that continues the line above is no whole statement.
func TestTripwireOpenContinuesLine(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	hits, _ := tripwire(rows, []byte("InputStream in =\r\n    entry.open();\r\nx();\r\n    data.open();"))
	if want := []hit{{2, SinkFile}}; !sameHits(hits, want) {
		t.Errorf("hits = %+v, want %+v", hits, want)
	}
}

// A file cut anywhere inside an empty call or a longer name is read to
// its last byte and no further.
func TestTripwireEndBoundaryCut(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join([]string{"a.find( )?.b", "a.open() ;", "HttpClientX.a?.get (u)", "HttpClientX<", "HttpClientX b\n =", "HttpClientX::y", "HttpClientX. /* a", "b */ c"}, "\n")
	for i := range len(text) + 1 {
		tripwire(rows, []byte(text[:i]))
	}
}
