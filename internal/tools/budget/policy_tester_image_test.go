package main

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// The tester's no-network container must run the Go that CI and go.mod use,
// pinned by digest: a stale tag tests external pull requests with another
// toolchain, and a bare tag can be moved to swap the image (#471, #447 A3).

var (
	pinnedGolang  = regexp.MustCompile(`^golang:([0-9]+\.[0-9]+(?:\.[0-9]+)?)@sha256:[0-9a-f]{64}$`)
	toolchainLine = regexp.MustCompile(`(?m)^toolchain\s+go([0-9]+\.[0-9]+(?:\.[0-9]+)?)\s*$`)
	golangTag     = regexp.MustCompile(`golang:([^\s@` + "`" + `"']+)`)
	// containerRun finds a run in either engine, in either command form.
	containerRun     = regexp.MustCompile(`\b(?:docker|podman)\s+(?:container\s+)?run\b`)
	lineContinuation = regexp.MustCompile(`\\[ \t]*\n`)
)

// dockerValueFlags are the docker run flags whose value is the next word.
// An unknown flag's value is read as the image, so the check fails closed.
var dockerValueFlags = map[string]bool{
	"-e": true, "--env": true, "-v": true, "--volume": true, "-w": true, "--workdir": true,
	"--network": true, "--net": true, "-u": true, "--user": true, "--mount": true,
	"--name": true, "--entrypoint": true, "--platform": true,
}

// toolchainVersion returns go.mod's toolchain version without the "go" prefix.
func toolchainVersion(gomod string) (string, error) {
	m := toolchainLine.FindAllStringSubmatch(strings.ReplaceAll(gomod, "\r\n", "\n"), -1)
	if len(m) != 1 {
		return "", fmt.Errorf("go.mod must have exactly one toolchain line, found %d", len(m))
	}
	return m[0][1], nil
}

func goModToolchain(t *testing.T, gomod string) string {
	t.Helper()
	version, err := toolchainVersion(gomod)
	if err != nil {
		t.Fatal(err)
	}
	return version
}

// testerImageProblems reports every container run in tester.md whose image is
// not golang:<version>@sha256:<64 hex>. Continued lines are joined first, so a
// command split with `\` is read whole.
func testerImageProblems(tester, version string) []string {
	text := lineContinuation.ReplaceAllString(strings.ReplaceAll(tester, "\r\n", "\n"), " ")
	var problems []string
	for _, line := range strings.Split(text, "\n") {
		for _, loc := range containerRun.FindAllStringIndex(line, -1) {
			command, _, _ := strings.Cut(line[loc[1]:], "`")
			problems = append(problems, imageVersionProblem(dockerRunImage(command), version)...)
		}
	}
	return problems
}

func imageVersionProblem(image, version string) []string {
	m := pinnedGolang.FindStringSubmatch(image)
	if m == nil {
		return []string{fmt.Sprintf("docker run image %q is not golang:<version>@sha256:<64 hex>", image)}
	}
	if m[1] != version {
		return []string{fmt.Sprintf("docker run image %q is Go %s, go.mod's toolchain is %s", image, m[1], version)}
	}
	return nil
}

// dockerRunImage returns the first word after the flags of a docker run
// command, or "" when there is none.
func dockerRunImage(command string) string {
	words := shellWords(command)
	for i := 0; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w, "-") {
			return w
		}
		if dockerValueFlags[w] {
			i++
		}
	}
	return ""
}

// shellWords splits on spaces outside double or single quotes; quotes stay in
// the words, which only flag values carry.
func shellWords(s string) []string {
	var words []string
	var word strings.Builder
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == ' ' || r == '\t':
			if word.Len() > 0 {
				words = append(words, word.String())
				word.Reset()
			}
			continue
		}
		word.WriteRune(r)
	}
	if word.Len() > 0 {
		words = append(words, word.String())
	}
	return words
}

// golangTagProblems reports golang image tags whose version is not go.mod's
// toolchain. AGENTS.md's Linux check is a convenience command, so it needs no
// digest, but it must not drift either.
func golangTagProblems(text, version string) []string {
	var problems []string
	for _, m := range golangTag.FindAllStringSubmatch(text, -1) {
		if m[1] != version {
			problems = append(problems, fmt.Sprintf("golang:%s is not go.mod's toolchain %s", m[1], version))
		}
	}
	return problems
}

func TestTesterImageFollowsToolchain(t *testing.T) {
	const (
		digest = "@sha256:69a66737734b5ce5a8fd0d5f4a6f2cfa052d4c5771d9617947b0603680551deb"
		flags  = `docker run --rm --network none -e GOPROXY=off -v "$PWD:/src:ro" -v "$(go env GOMODCACHE):/go/pkg/mod:ro" -w /src `
	)
	tests := []struct {
		name, tester string
		want         int
	}{
		{"pinned at toolchain", "run `" + flags + "golang:1.27.5" + digest + " go test ./...`.", 0},
		{"two pinned runs", "`" + flags + "golang:1.27.5" + digest + " go test` or `docker run golang:1.27.5" + digest + " go vet`", 0},
		{"no docker run", "take results from CI", 0},
		{"stale tag", "`" + flags + "golang:1.27.4" + digest + " go test ./...`", 1},
		{"newer tag", "`docker run golang:1.28.0" + digest + " go test`", 1},
		{"minor-only tag", "`docker run golang:1.27" + digest + " go test`", 1},
		{"no digest", "`" + flags + "golang:1.27.5 go test ./...`", 1},
		{"short digest", "`docker run golang:1.27.5@sha256:69a667 go test`", 1},
		{"uppercase digest", "`docker run golang:1.27.5@sha256:" + strings.Repeat("A", 64) + " go test`", 1},
		{"sha512 digest", "`docker run golang:1.27.5@sha512:" + strings.Repeat("a", 64) + " go test`", 1},
		{"digest with suffix", "`docker run golang:1.27.5" + digest + "x go test`", 1},
		{"other image", "`docker run --rm alpine" + digest + " sh`", 1},
		{"other registry", "`docker run evil.example/golang:1.27.5" + digest + " go test`", 1},
		{"no image", "`docker run --rm --network none`", 1},
		{"unknown flag value read as image", "`docker run --cap-add ALL golang:1.27.5" + digest + " go test`", 1},
		{"flag=value", "`docker run --network=none golang:1.27.5" + digest + " go test`", 0},
		{"one good one stale", "`docker run golang:1.27.5" + digest + " go test` `docker run golang:1.27.4" + digest + " go vet`", 1},
		{"crlf", "`docker run golang:1.27.5" + digest + " go test`\r\nnext", 0},
		{"docker container run stale", "`docker container run --rm golang:1.27.4" + digest + " go test`", 1},
		{"docker container run pinned", "`docker container run --rm golang:1.27.5" + digest + " go test`", 0},
		{"double space stale", "`docker  run --rm golang:1.27.4" + digest + " go test`", 1},
		{"podman run unpinned", "`podman run --rm golang:1.27.5 go test`", 1},
		{"podman container run stale", "`podman container run golang:1.27.4" + digest + " go test`", 1},
		{"continued pinned", "```\ndocker run --rm --network none \\\n  -v \"$PWD:/src:ro\" \\\n  golang:1.27.5" + digest + " go test ./...\n```", 0},
		{"continued stale", "```\ndocker run --rm \\\n  golang:1.27.4" + digest + " go test ./...\n```", 1},
		{"continued crlf unpinned", "```\r\ndocker run --rm \\\r\n  golang:1.27.5 go test\r\n```", 1},
		{"continued unknown flag", "```\ndocker run --cap-add \\\n  ALL golang:1.27.5" + digest + " go test\n```", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := testerImageProblems(tt.tester, "1.27.5"); len(got) != tt.want {
				t.Fatalf("problems %q, want %d", got, tt.want)
			}
		})
	}
}

func TestToolchainVersion(t *testing.T) {
	tests := []struct {
		name, gomod, want string
		wantErr           bool
	}{
		{"patch", "module x\n\ngo 1.25.0\n\ntoolchain go1.27.5\n", "1.27.5", false},
		{"crlf", "module x\r\ntoolchain go1.27.5\r\n", "1.27.5", false},
		{"minor", "module x\ntoolchain go1.28\n", "1.28", false},
		{"missing", "module x\n\ngo 1.27.5\n", "", true},
		{"two lines", "toolchain go1.27.5\ntoolchain go1.27.4\n", "", true},
		{"prerelease", "toolchain go1.28rc1\n", "", true},
		{"commented", "// toolchain go1.27.5\n", "", true},
		{"trailing text", "toolchain go1.27.5 evil\n", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := toolchainVersion(tt.gomod)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Fatalf("toolchainVersion = %q, %v; want %q, error %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestGolangTagsFollowToolchain(t *testing.T) {
	tests := []struct {
		name, text string
		want       int
	}{
		{"match", "`docker run --rm golang:1.27.5 go test -race ./...`", 0},
		{"match with digest", "golang:1.27.5@sha256:" + strings.Repeat("a", 64), 0},
		{"stale", "`docker run --rm golang:1.27.4 go test ./...`", 1},
		{"minor only", "`docker run golang:1.27 go test`", 1},
		{"two, one stale", "golang:1.27.5 and golang:1.26.9", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := golangTagProblems(tt.text, "1.27.5"); len(got) != tt.want {
				t.Fatalf("problems %q, want %d", got, tt.want)
			}
		})
	}
	version := goModToolchain(t, readRepoFile(t, "go.mod"))
	for _, name := range []string{"AGENTS.md", ".claude/agents/tester.md"} {
		for _, problem := range golangTagProblems(readRepoFile(t, name), version) {
			t.Errorf("%s: %s", name, problem)
		}
	}
}
