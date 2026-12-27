package discover

import "testing"

// #785: each Kotlin, Scala, Elixir and Ruby spelling gives exactly these
// kinds, and code that only looks like one gives none.
func TestTripwireJVMElixirRubySpellings(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		line string
		want []SinkKind
	}{
		{`val body = URL(url).readText()`, []SinkKind{SinkFile, SinkHTTPClient}},
		{`val b = File(dir, name).readBytes()`, []SinkKind{SinkFile}},
		{`val s = File(dir, name).readText()`, []SinkKind{SinkFile}},
		{`val out = Seq("sh", "-c", cmd).!!`, []SinkKind{SinkShell}},
		{`val out = cmd.!!`, []SinkKind{SinkShell}},
		{`val s = scala.io.Source.fromURL(url).mkString`, []SinkKind{SinkHTTPClient}},
		{`val s = Source.fromFile(path).mkString`, []SinkKind{SinkFile}},
		{`data = File.read!(path)`, []SinkKind{SinkFile}},
		{`Enum.map(paths, &File.read!/1)`, []SinkKind{SinkFile}},
		{`File.write!(path, data)`, []SinkKind{SinkFile}},
		{`Ecto.Adapters.SQL.query!(Repo, sql, [])`, []SinkKind{SinkSQL}},
		{`MyApp.Repo.query!(sql)`, []SinkKind{SinkSQL}},
		{`Req.get(url)`, []SinkKind{SinkHTTPClient}},
		{`Req.get!(url)`, []SinkKind{SinkHTTPClient}},
		{`Finch.build(:get, url)`, []SinkKind{SinkHTTPClient}},
		{`data = File.binread(path)`, []SinkKind{SinkFile}},
		{`body = URI(url).read`, []SinkKind{SinkHTTPClient}},
		{`body = URI.parse(url).read`, []SinkKind{SinkHTTPClient}},
		{`val l = File(dir, name).readLines()`, []SinkKind{SinkFile}},
		{`File(dir, name).writeText(s)`, []SinkKind{SinkFile}},
		{`File(dir, name).writeBytes(b)`, []SinkKind{SinkFile}},
		{`File.stream!(path)`, []SinkKind{SinkFile}},
		{`Enum.each(paths, &File.rm!/1)`, []SinkKind{SinkFile}},
		{`File.write(path, data)`, []SinkKind{SinkFile}},
		{`File.binwrite(path, data)`, []SinkKind{SinkFile}},
		{`data = IO.binread(path)`, []SinkKind{SinkFile}},
		{`Req.post!(url, json: data)`, []SinkKind{SinkHTTPClient}},
		{`Req.delete(url)`, []SinkKind{SinkHTTPClient}},
		// Near misses: a value only built, a namesake in another language.
		{`val f = File(dir, name)`, nil},
		{`val u = URL(url)`, nil},
		{`let u = URL(string: s)!`, nil},
		{`uri = URI.parse(url)`, nil},
		{`fun readText(name: String): String`, nil},
		{`const s = await navigator.clipboard.readText()`, nil},
		{`buf.readBytes(dst)`, nil},
		{`n = cache(base_url).read`, nil},
		{`$(url).ready(init)`, nil},
		{`if (load(url).readyState === 4) {`, nil},
		{`cache(url).readOnly = true`, nil},
		{`await navigator.clipboard.writeText(s)`, nil},
		{`logFile.write(line)`, nil},
		{`MyIO.binread(x)`, nil},
		{`log.Println(c.Req.Header, "Req. post (draft)")`, nil},
		{`val n = user!!.name!!.length`, nil},
		{`if (!!a && !b.c) {`, nil},
		{`const img = await ImageSource.fromFile(p)`, nil},
		{`val s = Source.fromString(text)`, nil},
		{`MyFile.read!(x)`, nil},
		{`Cache.query!(key)`, nil},
		{`MyRepo.query!(key)`, nil},
		{`const q = req.query!.id`, nil},
		{`if (Repo.query!==undefined) {`, nil},
		{`const h = req.get("Host")`, nil},
		{`c.Req.getHeader("Host")`, nil},
	}
	for _, tt := range tests {
		var want []hit
		for _, k := range tt.want {
			want = append(want, hit{1, k})
		}
		if hits, _ := tripwire(rows, []byte(tt.line)); !sameHits(hits, want) {
			t.Errorf("%q gives %+v, want %+v", tt.line, hits, want)
		}
	}
}
