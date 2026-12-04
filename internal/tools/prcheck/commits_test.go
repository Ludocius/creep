package main

import (
	"strings"
	"testing"
)

const (
	sha1 = "1111111111111111111111111111111111111111"
	sha2 = "2222222222222222222222222222222222222222"
	sha3 = "3333333333333333333333333333333333333333"
)

func TestTitleProblems(t *testing.T) {
	tests := []struct {
		title, want string
	}{
		{"feat: detect JWTs", ""},
		{"feat(redact): detect JWTs", ""},
		{"fix(report,cli): name files left out", ""},
		{"feat(config)!: drop model.preset in the project file", ""},
		{"feat!: drop v0 reports", ""},
		{"build(deps): Bump github.com/x/y from 1.8.0 to 1.9.0", ""},
		{"ci(deps): Bump actions/checkout from 7.0.0 to 7.0.1", ""},
		{`Revert "feat(redact): detect JWTs"`, ""},
		{`Revert "Revert "feat(redact)!: detect JWTs""`, ""},
		{`Revert "Update README.md"`, "is not a Conventional Commits title"},
		{`Revert "feature: x"`, `title type "feature" is not one of`},
		{`Revert "feat: x`, "is not a Conventional Commits title"},
		{`Revert ""`, "is not a Conventional Commits title"},
		{`revert "feat: x"`, "is not a Conventional Commits title"},
		{"feature(redact): detect JWTs", `title type "feature" is not one of`},
		{"Feat: detect JWTs", "is not a Conventional Commits title"},
		{"feat(redact) detect JWTs", "is not a Conventional Commits title"},
		{"feat(redact):detect JWTs", "is not a Conventional Commits title"},
		{"feat(redact): ", "is not a Conventional Commits title"},
		{"feat(redact):  detect", "is not a Conventional Commits title"},
		{"feat(): detect JWTs", "is not a Conventional Commits title"},
		{"feat(red act): detect JWTs", "is not a Conventional Commits title"},
		{"feat(redact)!!: detect JWTs", "is not a Conventional Commits title"},
		{"feat: detect\nJWTs", "is not a Conventional Commits title"},
		{"", "is not a Conventional Commits title"},
		{"Update README.md", "is not a Conventional Commits title"},
	}
	for _, tt := range tests {
		t.Run(tt.title, func(t *testing.T) {
			got := strings.Join(titleProblems(tt.title), "\n")
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Fatalf("titleProblems(%q) = %q, want %q", tt.title, got, tt.want)
			}
		})
	}
}

// A title is printed quoted, so control characters cannot forge CI output.
func TestTitleProblemsEscape(t *testing.T) {
	got := strings.Join(titleProblems("x\n::error::forged"), "")
	if strings.Contains(got, "\n") {
		t.Fatalf("problem %q holds a raw newline", got)
	}
}

func record(sha, parents, message string) string {
	return sha + " " + parents + "\n" + message + "\x00"
}

func TestSignoffProblems(t *testing.T) {
	signed := "feat: x\n\nbody\n\nSigned-off-by: A <a@example.com>\n"
	tests := []struct {
		name, log string
		count     int
		want      []string
	}{
		{"one signed", record(sha1, sha2, signed), 1, nil},
		{"lowercase key with co-author", record(sha1, sha2, "fix: y\n\nsigned-off-by: A <a@b>\nCo-Authored-By: B <b@c>\n"), 1, nil},
		{"CRLF message", record(sha1, sha2, strings.ReplaceAll(signed, "\n", "\r\n")), 1, nil},
		{"missing sign-off", record(sha1, sha2, "feat: x\n"), 1, []string{sha1}},
		{"sign-off only in the body", record(sha1, sha2, "feat: x\n\nSigned-off-by: A <a@b>\n\nCo-Authored-By: B <b@c>\n"), 1, []string{sha1}},
		{"empty sign-off", record(sha1, sha2, "feat: x\n\nSigned-off-by:   \n"), 1, []string{sha1}},
		{"multiple commits, one unsigned", record(sha1, sha2, signed) + record(sha2, sha3, "fix: y\n") + record(sha3, sha1, signed), 3, []string{sha2}},
		{"merge commit skipped", record(sha1, sha2+" "+sha3, "Merge branch 'main' into feat\n") + record(sha2, sha3, signed), 2, nil},
		{"no trailing NUL", strings.TrimSuffix(record(sha1, sha2, signed), "\x00"), 1, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commits, err := parseCommits(tt.log)
			if err != nil {
				t.Fatal(err)
			}
			got, err := signoffProblems(commits, tt.count)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("signoffProblems = %q, want commits %q", got, tt.want)
			}
			for i, sha := range tt.want {
				if !strings.Contains(got[i], sha) || !strings.Contains(got[i], "no Signed-off-by trailer") {
					t.Fatalf("problem %q does not name %s", got[i], sha)
				}
			}
		})
	}
}

// A wrong range or format must fail, never pass as fewer commits.
func TestSignoffFailsClosed(t *testing.T) {
	tests := []struct {
		name, log string
		count     int
	}{
		{"shallow range lists fewer", record(sha1, sha2, "feat: x\n\nSigned-off-by: A <a@b>\n"), 2},
		{"empty log", "", 1},
		{"no count in the event", "", 0},
		{"header not an object ID", "feat: x\n\nSigned-off-by: A <a@b>\x00", 1},
		{"short object ID", record("abc123", sha2, "feat: x\n"), 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commits, err := parseCommits(tt.log)
			if err == nil {
				_, err = signoffProblems(commits, tt.count)
			}
			if err == nil {
				t.Fatal("want an error")
			}
		})
	}
}
