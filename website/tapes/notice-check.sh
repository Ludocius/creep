#!/bin/sh
# Usage: notice-check.sh CREEP...
#
# make gifs runs it before any tape (#736): CREEP... is the command that
# starts the creep the tapes record (docker run ... /opt/creep/creep, the
# same binary, image and clock). It runs CREEP... version and fails when
# creep does not run, prints no version on stdout, or prints the staleness
# notice (#730) that creep scan, doctor and version print at info, so no GIF
# is recorded showing "is not a tagged release", "carries no build date" or
# "days old" for a build of the release being prepared. The version is read
# from stdout alone (docker may write "Unable to find image" to stderr
# first); the notice is looked for on both streams. Any failure to run or
# read fails closed.
set -u

if [ "$#" -eq 0 ]; then
	echo "usage: notice-check.sh CREEP..." >&2
	exit 2
fi

# clean drops control characters, so creep's output cannot move the cursor
# or forge a line in the recorder's terminal.
clean() { tr -d '\000-\010\013-\037\177'; }

fail() {
	echo "notice-check: $1" >&2
	exit 1
}

errf="$(mktemp)" || fail "cannot create a temporary file"
trap 'rm -f "$errf"' EXIT

out="$("$@" version 2>"$errf")"
code=$?
err="$(cat "$errf")" || fail "cannot read creep's stderr"
if [ "$code" -ne 0 ]; then
	echo "notice-check: creep version exited $code:" >&2
	printf '%s\n%s\n' "$out" "$err" | clean >&2
	exit 1
fi

first="$(printf '%s\n' "$out" | sed -n '1p' | clean)" || fail "cannot read creep's stdout"
version="${first#creep }"
bare="$(printf '%s' "$version" | tr -d ' \t')" || fail "cannot read creep's stdout"
if [ "$first" = "$version" ] || [ -z "$version" ] || [ "$version" != "$bare" ]; then
	fail "creep version printed no version: $first"
fi

notice="$(printf '%s\n%s\n' "$out" "$err" | grep -F ': notice: ')"
case $? in
0) ;;
1) notice="" ;;
*) fail "cannot search creep's output for the notice" ;;
esac
if [ -n "$notice" ]; then
	echo "notice-check: the GIFs would show the staleness notice:" >&2
	printf '%s\n' "$notice" | clean | sed 's/^/  /' >&2
	echo "Render them with the release being prepared, on a commit less than 60 days old:" >&2
	echo "  make gifs RELEASE_VERSION=vX.Y.Z" >&2
	exit 1
fi
echo "notice-check: $first prints no staleness notice"
