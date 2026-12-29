package main

import (
	"strings"
	"testing"
)

// trainSteps are the worlds in which the train would take each step, and
// the comparison that step rests on.
var trainSteps = []struct {
	step  string
	world func(*world)
	diff  string
	head  string
}{
	{stepPrep, func(*world) {}, headDiff, headSHA},
	{stepRC, merged, mergeDiff, mergeSHA},
	{stepFinal, published, mergeDiff, mergeSHA},
}

// Protection (#795, ADR 0048): at every step the train refuses when a review
// does not say which commit it covered, names one that is not in the
// release's history, or anything but an edit of README.md or AGENTS.md came
// after it.
func TestTrainRequiresReviewedCommit(t *testing.T) {
	line := func(sha string) string { return reviewedPrefix + " " + sha }
	notes := func(path string, n ...obj) func(*world, string) {
		return func(w *world, _ string) { w.replies[path] = n }
	}
	// newest is a last comment after one with a good record.
	newest := func(body string) func(*world, string) {
		return notes(pentestNotes, note("OWNER", line(reviewedSHA)), note("OWNER", body))
	}
	const notExact = "is not exactly that and one full commit ID"
	diff := func(v any) func(*world, string) { return func(w *world, path string) { w.replies[path] = v } }
	compared := func(key string, v any) obj { c := changes(); c[key] = v; return c }
	file := func(name, status string) obj {
		return compared("files", []obj{{"filename": name, "status": status}})
	}
	tests := []struct {
		name   string
		change func(w *world, diffPath string)
		want   string
	}{
		{"pentest has no comment", notes(pentestNotes), "release pentest, #801, has no maintainer's comment"},
		{"architecture review names no commit", notes(archNotes, note("OWNER", "Closed, no findings.")), "architecture review, #802, has no maintainer's comment"},
		{"an outsider names the commit", notes(pentestNotes, note("NONE", line(reviewedSHA))), "#801, has no maintainer's comment"},
		{"a past contributor names it", notes(pentestNotes, note("CONTRIBUTOR", line(reviewedSHA))), "#801, has no maintainer's comment"},
		{"a quoted line", newest("> " + line(reviewedSHA)), notExact},
		{"bold prefix", newest("**Reviewed commit:** " + otherSHA), notExact},
		{"bold before the colon", newest("**Reviewed commit**: " + otherSHA), notExact},
		{"list item", newest("- " + line(otherSHA)), notExact},
		{"in backticks", newest("`" + line(otherSHA) + "`"), notExact},
		{"lower case", newest(strings.ToLower(line(otherSHA))), notExact},
		{"no colon", newest("Reviewed commit " + otherSHA), notExact},
		{"bold inside the prefix", newest("Reviewed **commit:** " + otherSHA), notExact},
		{"words before the commit", newest("Reviewed commit (main) is " + otherSHA), notExact},
		{"hyphen", newest("Reviewed-commit: " + otherSHA), notExact},
		{"text before it", newest("Closed. " + line(otherSHA)), notExact},
		{"short commit ID", notes(pentestNotes, note("OWNER", line(reviewedSHA[:7]))), notExact},
		{"nothing after the prefix", notes(pentestNotes, note("OWNER", reviewedPrefix)), notExact},
		{"a branch", notes(pentestNotes, note("OWNER", line("main"))), notExact},
		{"text after the commit", notes(pentestNotes, note("OWNER", line(reviewedSHA+"/../x"))), notExact},
		{"two commits in one comment", notes(pentestNotes, note("OWNER", line(reviewedSHA)+"\n"+line(otherSHA))), notExact},
		{"newest line malformed after a good one", notes(pentestNotes, note("OWNER", line(reviewedSHA)), note("OWNER", line("bad"))), notExact},
		{"comments cannot be read", func(w *world, _ string) { w.replies[archNotes] = errServer }, "HTTP 502"},
		{"commit unknown", diff(errNotFound), "release pentest, #801, covered: read compare/"},
		{"comparison cannot be read", diff(errServer), "HTTP 502"},
		{"commit after the release", diff(compared("status", "behind")), "not an ancestor"},
		{"commit on another branch", diff(compared("status", "diverged")), "not an ancestor"},
		{"no status", diff(compared("status", "")), "not an ancestor"},
		{"another merge base", diff(compared("merge_base_commit", obj{"sha": otherSHA})), "not an ancestor"},
		{"no file list", diff(compared("files", nil)), "does not say what changed"},
		{"code changed", diff(changes("README.md", "internal/cli/scan.go")), "internal/cli/scan.go changed after"},
		{"workflow changed", diff(changes(".github/workflows/release.yml")), "release.yml changed after"},
		{"README.md of another directory", diff(changes("website/README.md")), "website/README.md changed after"},
		{"case differs", diff(changes("readme.md")), "readme.md changed after"},
		{"README.md removed", diff(file("README.md", "removed")), "README.md changed after"},
		{"a file renamed to AGENTS.md", diff(file("AGENTS.md", "renamed")), "AGENTS.md changed after"},
	}
	for _, s := range trainSteps {
		for _, tt := range tests {
			t.Run(s.step+"/"+tt.name, func(t *testing.T) {
				w := newWorld(t)
				s.world(w)
				tt.change(w, s.diff)
				code, log, output := runTrain(t, w, dispatchOptions)
				if code != 1 || output != "" || !strings.Contains(log, tt.want) {
					t.Fatalf("exit %d, log %q, output %q; want exit 1, %q and no step", code, log, output, tt.want)
				}
			})
		}
	}
}

// Each review counts on its own: one that covered the release does not
// stand in for the other, or for a second issue of the same kind.
func TestTrainChecksEveryReview(t *testing.T) {
	stale := []obj{note("OWNER", reviewedPrefix+" "+otherSHA)}
	for _, s := range trainSteps {
		for _, number := range []string{"802", "810"} {
			t.Run(s.step+"/"+number, func(t *testing.T) {
				w := newWorld(t)
				s.world(w)
				w.replies[issuesPath] = append(goodIssues(), reviewIssue(810, "v0.14.0 release pentest"))
				w.replies["issues/810/comments?"+page1] = reviewNotes()
				w.replies["issues/"+number+"/comments?"+page1] = stale
				late := changes("go.mod")
				late["merge_base_commit"] = obj{"sha": otherSHA}
				w.replies[comparePath(otherSHA, s.head)] = late
				code, log, output := runTrain(t, w, dispatchOptions)
				if code != 1 || output != "" || !strings.Contains(log, "#"+number+", covered") {
					t.Fatalf("exit %d, log %q, output %q; want a refusal for #%s", code, log, output, number)
				}
			})
		}
	}
}

// A review extended to a later commit counts from its newest record, and a
// comment that records nothing, or is not a maintainer's, changes nothing.
func TestTrainUsesNewestRecord(t *testing.T) {
	extended := []obj{
		note("OWNER", reviewedPrefix+" "+otherSHA),
		note("OWNER", "Extended.\n\n"+reviewedPrefix+" "+reviewedSHA),
		note("OWNER", "Thanks. The reviewed commit is on main."),
		note("NONE", reviewedPrefix+" "+otherSHA),
	}
	identical := changes()
	identical["status"] = "identical"
	for _, s := range trainSteps {
		for name, diff := range map[string]obj{"README.md edited": changes("README.md"), "nothing changed": identical} {
			t.Run(s.step+"/"+name, func(t *testing.T) {
				w := newWorld(t)
				s.world(w)
				w.replies[pentestNotes], w.replies[archNotes], w.replies[s.diff] = extended, extended, diff
				code, log, output := runTrain(t, w, dispatchOptions)
				if code != 0 || !strings.HasPrefix(output, "step="+s.step+"\n") {
					t.Fatalf("exit %d, log %q, output %q; want the step %s", code, log, output, s.step)
				}
			})
		}
	}
}
