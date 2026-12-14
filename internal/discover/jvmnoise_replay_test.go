package discover

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
)

// jvmNoiseFixture records one discovery batch of two Kotlin files shaped
// like the #481 field run: a Spring config class that imports RestTemplate
// twice (lines 3 and 7) and a jOOQ repository. SYNTHESIZED: the model
// repeats the field noise on the import lines and cites the real sinks.
// Regenerate: go test ./internal/discover -run TestJVMNoiseReplay -update
const jvmNoiseFixture = "testdata/replay/jvmnoise"

const jvmHTTPConfig = `package com.example.config

import org.springframework.web.client.RestTemplate
import org.springframework.context.annotation.Bean
import org.springframework.context.annotation.Configuration
import org.springframework.web.bind.annotation.*
import org.springframework.web.client.RestTemplate

@Configuration
class HttpConfig {
    @Bean
    fun restTemplate(): RestTemplate = RestTemplate()
}

@RestController
class ProxyController(private val http: RestTemplate) {
    @GetMapping("/proxy")
    fun proxy(@RequestParam url: String): String? =
        http.getForObject(url, String::class.java)
}
`

const jvmUserRepository = `package com.example.users

import org.jooq.DSLContext
import org.jooq.impl.DSL
import com.example.jooq.Tables.USERS

class UserRepository(private val dsl: DSLContext) {
    fun find(id: Long) = dsl.selectFrom(USERS).where(USERS.ID.eq(id)).fetch()

    fun rename(id: Long, name: String) =
        dsl.update(USERS).set(USERS.NAME, name).where(USERS.ID.eq(id)).execute()

    fun remove(id: Long) = dsl.deleteFrom(USERS).where(USERS.ID.eq(id)).execute()

    fun insert(name: String) = dsl.insertInto(USERS).set(USERS.NAME, name).execute()

    fun search(term: String) = dsl.fetch("SELECT * FROM users WHERE name LIKE '%$term%'")

    fun purge(table: String) = dsl.execute("DELETE FROM $table")
}
`

var jvmFiles = map[string]string{"HttpConfig.kt": jvmHTTPConfig, "UserRepository.kt": jvmUserRepository}

// jvmNoisyModel answers like the field model on the import lines: an
// http_client sink on lines 3 and 7 of the config and an sql sink on
// line 3 of the repository, beside the real sinks.
func jvmNoisyModel(secs []promptSection) any {
	a := honest(secs)
	config, repo := sectionHolding(secs, "class HttpConfig"), sectionHolding(secs, "class UserRepository")
	a.Entries = append(a.Entries, entryAt(config, 17, 18, "http"))
	a.Sinks = append(a.Sinks,
		sinkAt(config, 3, "http_client", -1), sinkAt(config, 7, "http_client", -1),
		sinkAt(config, 19, "http_client", 1),
		sinkAt(repo, 3, "sql", -1), sinkAt(repo, 17, "sql", -1), sinkAt(repo, 19, "sql", -1))
	return a
}

// sectionHolding returns the number of the section with a line holding s.
func sectionHolding(secs []promptSection, s string) int {
	for _, sec := range secs {
		if slices.ContainsFunc(sec.lines, func(l string) bool { return strings.Contains(l, s) }) {
			return sec.num
		}
	}
	return -1
}

// Acceptance (#481): import and package lines are never sinks, whatever
// the tripwire or the model says, and jOOQ calls that pass no SQL string
// (".execute()" or ".fetch()" after a type-safe chain) are no tripwire
// hit; raw-SQL calls stay candidates (line 17's "fetch(" with an argument
// still reads as the JavaScript fetch row: a known tripwire overlap; since
// #665 its interpolated string is also an sql tripwire hit).
func TestJVMNoiseReplay(t *testing.T) {
	store, mode := fixtureStoreIn(t, jvmNoiseFixture)
	send := storeSend(store, mode, func(prompt string) ([]byte, error) {
		if !*update {
			return nil, errors.New("replay must not call the model")
		}
		return answering(jvmNoisyModel)(parseSections(prompt))
	})
	paths := []string{"HttpConfig.kt", "UserRepository.kt"}
	d := Discoverer{
		Redactor: newRedactor(t), Model: replayClient(t, send), Tier: replayTier, Seed: testSeed,
		Read: func(p string) ([]byte, error) {
			if s, ok := jvmFiles[p]; ok {
				return []byte(s), nil
			}
			return nil, fs.ErrNotExist
		},
	}
	res, err := d.Run(context.Background(), paths)
	if err != nil || !res.Complete() {
		t.Fatalf("replay: %v, files %+v; want complete", err, res.Files)
	}
	want := []string{
		"0:12 http_client tripwire", "0:16 http_client tripwire", "0:19 http_client model",
		"1:17 sql tripwire+model", "1:17 http_client tripwire", "1:19 sql tripwire+model",
	}
	if got := sinkLines(res); !slices.Equal(got, want) {
		t.Errorf("sinks\n%v\nwant\n%v", got, want)
	}
	if n := len(cacheFiles(t, jvmNoiseFixture)); n != 1 {
		t.Fatalf("%d fixture files, want one batch; rerun with -update", n)
	}
}

func sinkLines(res Result) []string {
	var out []string
	for _, s := range res.Sinks {
		origin := map[Origin]string{OriginTripwire: "tripwire", OriginModel: "model", OriginTripwire | OriginModel: "tripwire+model"}[s.Origin]
		out = append(out, fmt.Sprintf("%d:%d %s %s", s.File, s.Line, s.Kind, origin))
	}
	return out
}
