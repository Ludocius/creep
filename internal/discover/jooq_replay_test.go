package discover

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// jooqFixture holds one discovery batch of a Java jOOQ repository per
// model behavior (#508). SYNTHESIZED: "note" answers as the prompt's
// query-builder note asks, "noisy" also proposes sql on the type-safe
// chains, as the model did before the note, and "omits" applies the note
// too broadly and names only the concatenated execute (#665). Each pins
// what the union makes of the answer, not a model's judgement.
// Regenerate: go test ./internal/discover -run TestJOOQBuilderReplay -update
const jooqFixture = "testdata/replay/jooq"

const jooqRepository = `package com.example.users;

import static com.example.jooq.Tables.USERS;

import org.jooq.DSLContext;
import org.jooq.impl.DSL;

public class UserRepository {
    private final DSLContext dsl;

    public UserRepository(DSLContext dsl) {
        this.dsl = dsl;
    }

    public Object find(long id) {
        return dsl.selectFrom(USERS).where(USERS.ID.eq(id)).fetch();
    }

    public int rename(long id, String name) {
        return dsl.update(USERS).set(USERS.NAME, name).where(USERS.ID.eq(id)).execute();
    }

    public int purge(String table) {
        return dsl.execute("DELETE FROM " + table);
    }

    public Object filter(String userInput) {
        return dsl.selectFrom(USERS).where(DSL.condition(userInput)).fetch();
    }
}
`

// The lines of jooqRepository the test names, found by their text so the
// fixture and the expectations cannot drift apart.
var (
	jooqFind      = lineOf(jooqRepository, "dsl.selectFrom(USERS).where(USERS.ID.eq(id))")
	jooqRename    = lineOf(jooqRepository, "dsl.update(USERS)")
	jooqConcat    = lineOf(jooqRepository, `dsl.execute("DELETE FROM " + table)`)
	jooqCondition = lineOf(jooqRepository, "DSL.condition(userInput)")
)

// lineOf returns the 1-based number of the first line of src holding s.
func lineOf(src, s string) int {
	for i, l := range strings.Split(src, "\n") {
		if strings.Contains(l, s) {
			return i + 1
		}
	}
	return -1
}

// jooqModel answers with an sql sink on each of lines in the repository.
func jooqModel(lines ...int) func(secs []promptSection) any {
	return func(secs []promptSection) any {
		a := honest(secs)
		repo := sectionHolding(secs, "class UserRepository")
		for _, l := range lines {
			a.Sinks = append(a.Sinks, sinkAt(repo, l, "sql", -1))
		}
		return a
	}
}

// Acceptance (#508): a type-safe jOOQ chain that passes no SQL string is
// no sql sink when the model follows the prompt's note, while a raw-SQL
// call stays one, built from a concatenated string (dsl.execute) or a
// Condition parsed from a variable (DSL.condition, no string literal).
// The note only lets the model omit the kind: creep never drops a model
// proposal on a builder line (ADR 0017 union-only, no lexical filter), so
// a model that ignores the note keeps its sinks there. Both raw-SQL lines
// are tripwire hits (#665), so a model that omits them cannot lose them.
func TestJOOQBuilderReplay(t *testing.T) {
	at := func(line int, origin string) string { return "0:" + strconv.Itoa(line) + " sql " + origin }
	cases := []struct {
		name  string
		model func(secs []promptSection) any
		want  []string
	}{
		{
			name:  "note",
			model: jooqModel(jooqConcat, jooqCondition),
			want:  []string{at(jooqConcat, "tripwire+model"), at(jooqCondition, "tripwire+model")},
		},
		{
			name:  "omits",
			model: jooqModel(jooqConcat),
			want:  []string{at(jooqConcat, "tripwire+model"), at(jooqCondition, "tripwire")},
		},
		{
			name:  "noisy",
			model: jooqModel(jooqFind, jooqRename, jooqConcat, jooqCondition),
			want: []string{
				at(jooqFind, "model"), at(jooqRename, "model"),
				at(jooqConcat, "tripwire+model"), at(jooqCondition, "tripwire+model"),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := replayJOOQ(t, filepath.Join(jooqFixture, tc.name), tc.model)
			if got := sinkLines(res); !slices.Equal(got, tc.want) {
				t.Errorf("sinks\n%v\nwant\n%v", got, tc.want)
			}
		})
	}
}

// replayJOOQ runs discovery on the repository from the store in dir,
// recording model's answer there under -update.
func replayJOOQ(t *testing.T, dir string, model func(secs []promptSection) any) Result {
	t.Helper()
	store, mode := fixtureStoreIn(t, dir)
	send := storeSend(store, mode, func(prompt string) ([]byte, error) {
		if !*update {
			return nil, errors.New("replay must not call the model")
		}
		return answering(model)(parseSections(prompt))
	})
	d := Discoverer{
		Redactor: newRedactor(t), Model: replayClient(t, send), Tier: replayTier, Seed: testSeed,
		Read: func(p string) ([]byte, error) {
			if p == "UserRepository.java" {
				return []byte(jooqRepository), nil
			}
			return nil, fs.ErrNotExist
		},
	}
	res, err := d.Run(context.Background(), []string{"UserRepository.java"})
	if err != nil || !res.Complete() {
		t.Fatalf("replay: %v, files %+v; want complete", err, res.Files)
	}
	if n := len(cacheFiles(t, dir)); n != 1 {
		t.Fatalf("%d fixture files, want one batch; rerun with -update", n)
	}
	return res
}
