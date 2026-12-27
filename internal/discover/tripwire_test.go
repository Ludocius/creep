package discover

import (
	"strings"
	"testing"
)

// Every row of the shipped table matches its own fixture line with its
// kind, and the table stays within ADR 0017's limits.
func TestTripwireRowsMatchFixtures(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) > maxTripwireRows {
		t.Fatalf("%d rows, cap %d", len(rows), maxTripwireRows)
	}
	kinds := map[SinkKind]bool{}
	for _, r := range rows {
		kinds[r.kind] = true
		if !r.matches([]byte(r.fixture)) {
			t.Errorf("row %s %q does not match its fixture %q", r.kind, r.token, r.fixture)
		}
		hits, _ := tripwire(rows, []byte(r.fixture))
		if !containsHit(hits, 1, r.kind) {
			t.Errorf("fixture %q gives %+v, want a %s hit", r.fixture, hits, r.kind)
		}
	}
	for _, k := range sinkKinds {
		if !kinds[k.kind] {
			t.Errorf("no row for kind %s", k.name)
		}
	}
}

// #662 T1: fetch on a receiver that is no jOOQ DSLContext is no sql
// candidate of the shipped table, whatever its argument.
func TestTripwireFetchIsNoSQLOffJOOQ(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"ENV.fetch(key)", "Rails.cache.fetch(cache_key) do", "opts.fetch(name, nil)", "window.fetch(url)"} {
		hits, _ := tripwire(rows, []byte(line))
		if containsHit(hits, 1, SinkSQL) {
			t.Errorf("%q gives %+v, want no sql hit", line, hits)
		}
	}
}

func containsHit(hits []hit, line uint32, kind SinkKind) bool {
	for _, h := range hits {
		if h.line == line && h.kind == kind {
			return true
		}
	}
	return false
}

// F7: the identifier rule applies only to signatures that start with an
// identifier byte; one that starts with punctuation, like ".raw(", matches
// after any byte. A signature ending in "(" after an identifier byte also
// takes spaces or tabs before the "(", never a line break.
func TestSignatureBoundary(t *testing.T) {
	tests := []struct {
		token, line string
		want        bool
	}{
		{"open(", "f = open(p)", true},
		{"open(", "open(p)", true},
		{"open(", "fopen(p)", false},
		{"open(", "fopen(p); open(q)", true},
		{"open(", "_open(p)", false},
		{"open(", "x9open(p)", false},
		{"open(", "os.open(p)", true},
		{"execute(", "cursor.execute(q)", true},
		{"execute(", "reexecute(q)", false},
		{".raw(", "User.objects.raw(q)", true},
		{".raw(", "x.raw(q)", true},
		{".raw(", ".raw(q)", true},
		{".raw(", "x.rawish(q)", false},
		{"$where", "{ $where: f }", true},
		{"$where", "x$where", true},
		{"%x(", "o = %x(ls)", true},
		{"exec(", "exec (cmd)", true},
		{"exec(", "cp.exec\t (cmd)", true},
		{"os.system(", "os.system (cmd)", true},
		{"Process.Start(", "Process.Start (p)", true},
		{"exec(", "executor (cmd)", false},
		{"exec(", "exec x(cmd)", false},
		{"exec(", "exec\n(cmd)", false},
		{"exec(", "exec ", false},
		{"system \"", "system \"ls\"", true},
		{"system \"", "system  \"ls\"", false},
		// #481: "(+" asks for an argument, so a statement whose SQL was
		// given elsewhere (jOOQ, a prepared statement) is not a hit.
		{"execute(+", "cursor.execute(q)", true},
		{"execute(+", "dsl.execute(\"DELETE FROM t WHERE id = \" + id)", true},
		{"execute(+", "cursor.execute (q)", true},
		{"execute(+", "dsl.insertInto(T).set(T.A, a).execute()", false},
		{"execute(+", "ps.execute( \t)", false},
		{"execute(+", "ps.execute ()", false},
		{"execute(+", "ps.execute(); stmt.execute(sql)", true},
		{"execute(+", "dsl.execute(", true},
		{"execute(+", "dsl.execute(\n  sql)", true},
		{"execute(+", "reexecute(q)", false},
		{"execute(+", "execute", false},
		{"fetch(+", "dsl.selectFrom(USERS).fetch()", false},
		{"fetch(+", "const r = await fetch(url)", true},
		// #665: "(?" asks for a plain-SQL string as the first argument, so
		// a type-safe jOOQ argument is no hit.
		{"DSL.condition(?", "DSL.condition(userInput)", true},
		{"DSL.condition(?", "DSL.condition( userInput )", true},
		{"DSL.condition(?", "DSL.condition (q, a, b)", true},
		{"DSL.condition(?", `DSL.condition("name = '" + name + "'")`, true},
		{"DSL.condition(?", `DSL.condition("name = '$name'")`, true},
		{"DSL.condition(?", `DSL.condition("name = '${req.name}'")`, true},
		{"DSL.condition(?", `DSL.condition("a = \"" + x)`, true},
		{"DSL.condition(?", "DSL.condition(prefix + x)", true},
		{"DSL.condition(?", "DSL.condition(USERS.ID.eq(id))", false},
		{"DSL.condition(?", "DSL.condition(flag())", false},
		{"DSL.condition(?", "DSL.condition(cond.and(x))", false},
		{"DSL.condition(?", "DSL.condition(TRUE)", false},
		{"DSL.condition(?", `DSL.condition("a = 1")`, false},
		{"DSL.condition(?", `DSL.condition("a = 1", x)`, false},
		{"DSL.condition(?", `DSL.condition("a = 1`, false},
		{"DSL.condition(?", "DSL.condition()", false},
		{"DSL.condition(?", "DSL.condition(\n  q)", false},
		{"DSL.condition(?", "XDSL.condition(q)", false},
		{"DSL.condition(?", "DSL.conditions(q)", false},
		{"DSL.field(?", "DSL.field(name(\"a\"), Integer.class)", false},
		{"DSL.field(?", "DSL.field(sql, Integer.class)", true},
		{"DSL.table(?", "DSL.table(Tables.USERS)", false},
		{"DSL.table(?", "DSL.table(tableName)", true},
		{"dsl.fetch(?", "dsl.selectFrom(USERS).fetch()", false},
		{"dsl.fetch(?", "dsl.fetch(USERS, USERS.ID.eq(id))", false},
		{"dsl.fetch(?", "q.fetch(r -> r.get(0))", false},
		{"dsl.fetch(?", `dsl.fetch("SELECT 1")`, false},
		{"dsl.fetch(?", `dsl.fetch("SELECT * FROM t WHERE a = " + a)`, true},
		{"dsl.fetch(?", "dsl.fetch(sql)", true},
		{"dsl.fetch(?", "dsl.fetch(" + `"` + strings.Repeat("x", maxPlainArgBytes) + `" + a)`, false},
		// #662 T1: fetch on other receivers takes a plain name too.
		{"dsl.fetch(?", "ENV.fetch(key)", false},
		{"dsl.fetch(?", "Rails.cache.fetch(cache_key) do", false},
		{"dsl.fetch(?", "opts.fetch(name, nil)", false},
		{"dsl.fetch(?", "window.fetch(url)", false},
		{"dsl.fetch(?", "mydsl.fetch(sql)", false},
		{"dsl.fetch(?", "this.dsl.fetch(sql)", true},
		{"ctx.fetch(?", "ENV.fetch(key)", false},
		{"ctx.fetch(?", "Rails.cache.fetch(cache_key) do", false},
		{"ctx.fetch(?", "opts.fetch(name, nil)", false},
		{"ctx.fetch(?", "window.fetch(url)", false},
		{"ctx.fetch(?", "ctx.fetch(sql)", true},
		{"create.fetch(?", "ENV.fetch(key)", false},
		{"create.fetch(?", "Rails.cache.fetch(cache_key) do", false},
		{"create.fetch(?", "opts.fetch(name, nil)", false},
		{"create.fetch(?", "window.fetch(url)", false},
		{"create.fetch(?", "create.fetch(sql)", true},
		// #507: a bare-name call that asks for a shell is a hit on its own
		// line, whatever name it was imported as.
		{"shell=True", "run(cmd, shell=True)", true},
		{"shell=True", "sp.call(cmd,shell=True)", true},
		{"shell=True", "use_shell=True", false},
		{"shell=True", "loginshell=True", false},
		{"shell=True", "shell=False", false},
		{"shell = True", "run(cmd, shell = True)", true},
		{"shell = True", "use_shell = True", false},
		{"shell = True", "run(cmd, shell  = True)", false},
	}
	for _, tt := range tests {
		s, err := parseSignature("sql\t" + tt.token + "\tfixture")
		if err != nil {
			t.Fatal(err)
		}
		if got := s.matches([]byte(tt.line)); got != tt.want {
			t.Errorf("%q in %q = %v, want %v", tt.token, tt.line, got, tt.want)
		}
	}
}

// Spellings from the #268 reviews get the kind on their line, including
// those an older row already covers (C system and popen).
func TestTripwireSpellings(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		line string
		kind SinkKind
	}{
		{`  system(cmd);`, SinkShell},
		{`FILE *f = popen(cmd, "r");`, SinkShell},
		{`execvp (argv[0], argv);`, SinkShell},
		{`proc = await asyncio.create_subprocess_shell(cmd)`, SinkShell},
		{`const { stdout } = await execa("sh", ["-c", cmd]);`, SinkShell},
		{`my $o = qx(cat $f);`, SinkShell},
		{`await Process.run("sh", ["-c", cmd]);`, SinkShell},
		{`os.system (cmd)`, SinkShell},
		{`$r = $db->query("SELECT * FROM t WHERE id = $id");`, SinkSQL},
		{`Cursor c = db.rawQuery("SELECT * FROM t WHERE id = " + id, null);`, SinkSQL},
		{`res = PQexec(conn, buf);`, SinkSQL},
		{`rs = ps.executeQuery("SELECT * FROM t WHERE id = " + id);`, SinkSQL},
		{`stmt.executeUpdate(sql);`, SinkSQL},
	}
	for _, tt := range tests {
		hits, _ := tripwire(rows, []byte(tt.line))
		if !containsHit(hits, 1, tt.kind) {
			t.Errorf("%q gives %+v, want a %s hit", tt.line, hits, tt.kind)
		}
	}
}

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
		// Near misses: a value only built, a namesake in another language.
		{`val f = File(dir, name)`, nil},
		{`val u = URL(url)`, nil},
		{`let u = URL(string: s)!`, nil},
		{`uri = URI.parse(url)`, nil},
		{`fun readText(name: String): String`, nil},
		{`const s = await navigator.clipboard.readText()`, nil},
		{`buf.readBytes(dst)`, nil},
		{`n = cache(base_url).read`, nil},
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

func TestTripwireLinesAndCap(t *testing.T) {
	rows, err := loadTripwire()
	if err != nil {
		t.Fatal(err)
	}
	text := "x = 1\r\nos.system(a); subprocess.run(b)\n\nrequests.get(u); open(f)\nlast = eval(x)"
	hits, cut := tripwire(rows, []byte(text))
	want := []hit{{2, SinkShell}, {4, SinkFile}, {4, SinkHTTPClient}, {5, SinkCodeEval}}
	if cut || !sameHits(hits, want) {
		t.Errorf("hits = %+v cut %v, want %+v", hits, cut, want)
	}
	flood := strings.Repeat("os.system(x)\n", MaxTripwireHits+1)
	hits, cut = tripwire(rows, []byte(flood))
	if !cut || len(hits) != MaxTripwireHits {
		t.Errorf("%d hits, cut %v; want the cap and cut", len(hits), cut)
	}
	hits, cut = tripwire(rows, []byte(strings.Repeat("os.system(x)\n", MaxTripwireHits)))
	if cut || len(hits) != MaxTripwireHits {
		t.Errorf("%d hits, cut %v at exactly the cap; want no cut", len(hits), cut)
	}
}

func sameHits(got, want []hit) bool {
	if len(got) != len(want) {
		return false
	}
	for _, w := range want {
		if !containsHit(got, w.line, w.kind) {
			return false
		}
	}
	return true
}

func TestParseTripwireRejects(t *testing.T) {
	for _, data := range []string{
		"",
		"sql\texecute(",
		"xss\tinnerHTML\tel.innerHTML = x",
		"sql\tx\tx",
		"sql\t" + strings.Repeat("a", maxSignatureBytes+1) + "\tfixture",
		strings.Repeat("sql\texecute(\tcursor.execute(q)\n", maxTripwireRows+1),
	} {
		if _, err := parseTripwire(data); err == nil {
			t.Errorf("parseTripwire(%.40q) accepted a broken table", data)
		}
	}
}

// BenchmarkTripwire measures the documented worst case: a file at
// redact.MaxFileBytes. Empty and one-byte lines were the slow shape of a
// per-line matcher; near-misses make the searches resume after each
// rejected occurrence; blanks test the call skip; dense hits test the
// per-row cap; expressions are near-misses of every CI row (#563), also
// in other case, with blanks, in index syntax and as bare "${{" (#585),
// with blanks around "." and in "[ ]", as calls and as bare "(" (#622),
// with blanks before "(" and non-ASCII whitespace (#624), and as long
// expressions with no hit, one left open to the end and conditions (#621).
func BenchmarkTripwire(b *testing.B) {
	rows, err := loadTripwire()
	if err != nil {
		b.Fatal(err)
	}
	shapes := map[string][]byte{
		"empty lines":  fill("\n"),
		"1-byte lines": fill("x\n"),
		"x( lines":     fill("x(\n"),
		"short lines":  fill("fopen(x) reexecute(y) xspawn(z)\n"),
		"one line":     fill("xopen(xexec(xeval(xsystem("),
		"blanks":       fill("exec        x"),
		"hits":         fill("os.system(x)\n"),
		"code":         fill("    rows = db.execute(query).fetchall()\n"),
		"expressions":  fill("run: echo ${{ github.event.issue.number }}\n"),
		// #585: expression rows fold case, skip blanks and read index syntax.
		"folded expressions": fill("run: echo ${{ GitHub.Event.Issue.Number }}\n"),
		"blank expressions":  fill("${{ \t \t \t \t github.event.x\n"),
		"index expressions":  fill("${{ github['event']['issue']['number'] }}\n"),
		"opens":              fill("${{"),
		// #622: blanks around "." and in "[ ]", and toJSON as a folded call.
		"dot blank expressions":   fill("${{ github . event . issue . number }}\n"),
		"index blank expressions": fill("${{ github[ 'event' ][ 'issue' ][ 'number' ] }}\n"),
		"calls":                   fill("run: echo '${{ toJSON( github.event_name ) }}'\n"),
		"parens":                  fill("("),
		// #624: blanks before "(" and non-ASCII whitespace.
		"blank calls":  fill("run: echo '${{ toJSON \t (github.sha) }}'\n"),
		"blank parens": fill("x  ("),
		"wide blanks":  fill("${{\u00a0github\u3000.\u00a0event\u2003.\u00a0number }}\n"),
		// #621: every name in an expression is tried, up to "}}" or the end.
		"long expressions":    fill("run: echo ${{ format('{0} {1}', github.event.issue.number, github.sha) || github.event_name == 'x' && steps.a.outputs.b }}\n"),
		"unclosed expression": append([]byte("${{ "), fill("github.event.issue.number || ")...),
		"conditions":          fill("  - if: ${{ github.event_name == 'x' && github.event.issue.number }}\n"),
		// #634: '…' strings are skipped, "}}" and names in them included.
		"strings":         fill(`run: echo ${{ format('{{"title":"{0}"}} it''s github.x', github.event.issue.number) }}` + "\n"),
		"quote flood":     append([]byte("${{ "), fill("'")...),
		"unclosed string": append([]byte("${{ '"), fill("github.event.issue.number }} ")...),
		// #665: "(?" rows read the first argument, at most maxPlainArgBytes.
		"plain args":     fill(`dsl.fetch("dsl.fetch(q DSL.condition(sql `),
		"plain literals": fill(`ctx.fetch("` + strings.Repeat("x", maxPlainArgBytes) + "\n"),
	}
	for name, text := range shapes {
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(text)))
			for b.Loop() {
				tripwire(rows, text)
			}
		})
	}
}

func fill(unit string) []byte {
	return []byte(strings.Repeat(unit, (1<<20)/len(unit)))
}
