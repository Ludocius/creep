#!/bin/sh
# Usage: notice-check.sh CREEP...
#
# make gifs runs it before any tape (#736): CREEP... is the command that
# starts the creep the tapes record (docker run ... /opt/creep/creep, the
# same binary, image and clock). It runs CREEP... version and fails when
# creep does not run, prints no version, or prints the staleness notice
# (#730) that creep scan, doctor and version print at info, so no GIF is
# recorded showing "is not a tagged release", "carries no build date" or
# "days old" for a build of the release being prepared.
set -u

if [ "$#" -eq 0 ]; then
	echo "usage: notice-check.sh CREEP..." >&2
	exit 2
fi

# clean drops control characters, so creep's output cannot move the cursor
# or forge a line in the recorder's terminal.
clean() { tr -d '\000-\010\013-\037\177'; }

out="$("$@" version 2>&1)"
code=$?
if [ "$code" -ne 0 ]; then
	echo "notice-check: creep version exited $code:" >&2
	printf '%s\n' "$out" | clean >&2
	exit 1
fi
first="$(printf '%s\n' "$out" | sed -n '1p' | clean)"
case "$first" in
"creep "?*) ;;
*)
	echo "notice-check: creep version printed no version: $first" >&2
	exit 1
	;;
esac
notice="$(printf '%s\n' "$out" | grep -F ': notice: ' | clean)"
if [ -n "$notice" ]; then
	echo "notice-check: the GIFs would show the staleness notice:" >&2
	printf '  %s\n' "$notice" >&2
	echo "Render them with the release being prepared, on a commit less than 60 days old:" >&2
	echo "  make gifs RELEASE_VERSION=vX.Y.Z" >&2
	exit 1
fi
echo "notice-check: $first prints no staleness notice"
