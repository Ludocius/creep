#!/usr/bin/env bash
# Opens a pull request on Ludocius/creep that moves the in-repo Homebrew cask
# (Casks/creep.rb) and Scoop manifest (bucket/creep.json) to the release
# goreleaser wrote into dist/ (#344, ADR 0033, ADR 0040). The release
# workflow's package-repos job runs it on a fresh runner, after the release is
# public and the job has checked checksums.txt's cosign signature, so a
# manifest never names a draft or unverified asset. brew and scoop install
# from main, so nothing reaches users until the maintainer merges the pull
# request after its checks, package-check included, pass. Without
# PACKAGE_REPOS_TOKEN, or for a prerelease tag, it opens nothing and says why,
# and the release still succeeds. It never moves a file back to an older
# version, and skips a file main already holds for this release.
#
# The commit comes from the GraphQL createCommitOnBranch mutation, so GitHub
# signs it. The token is the maintainer's, not GITHUB_TOKEN: a pull request
# opened with GITHUB_TOKEN triggers no workflow, so its required checks would
# never run and it could never be merged.
#
# Usage: package-repos.sh <tag> <dist dir>
#        package-repos.sh --check-pins <tag> <version> <dist dir>
# The second form only checks the pins, for the snapshot in the PR dry-run,
# whose version is not its tag.
set -euo pipefail
shopt -s inherit_errexit

repo=Ludocius/creep
downloads=https://github.com/$repo/releases/download
cask=Casks/creep.rb
manifest=bucket/creep.json

fail() { echo "::error::$*" >&2; exit 1; }

# file_version prints the first `version` value of a cask or a manifest.
file_version() { # file
  grep -m1 -oE '^\s*("version":|version)\s+"[^"]+"' "$1" | sed -E 's/.*"([^"]+)"$/\1/' || true
}

# pin_pairs prints "<sha256> <url>" for each archive a cask or manifest pins,
# in file order. The cask writes sha256 before url and the manifest url before
# hash, but each block holds one of each, so the nth sum belongs to the nth url.
pin_pairs() { # file version
  local url
  paste -d' ' \
    <(grep -oE '^\s*(sha256|"hash":)\s+"[^"]*"' "$1" | sed -E 's/.*"([^"]*)"$/\1/') \
    <(grep -oE '^\s*(url|"url":)\s+"[^"]*"' "$1" | sed -E 's/.*"([^"]*)"$/\1/') |
    while read -r sum url; do echo "$sum ${url//'#{version}'/$2}"; done
}

# check_pins fails unless file is at version and pins, at release URLs of tag,
# exactly the archives checksums.txt lists for its platforms, each by its sum.
check_pins() { # file tag version archive-regex
  local want got=() sum url
  test -s "$1" || fail "$1 was not generated"
  test "$(file_version "$1")" = "$3" || fail "$1 is not at version $3"
  want="$(grep -E "^[0-9a-f]{64}  creep_${3//./\\.}_$4\$" "$dist/checksums.txt" | sort || true)"
  test -n "$want" || fail "checksums.txt lists no archive for $1"
  while read -r sum url; do
    [[ "$sum" =~ ^[0-9a-f]{64}$ ]] || fail "$1 has a url without a sha256"
    [[ "$url" == "$downloads/$2/"* ]] || fail "$1 names $url, not an asset of release $2"
    got+=("$sum  ${url##*/}")
  done < <(pin_pairs "$1" "$3")
  test "$(printf '%s\n' "${got[@]}" | sort)" = "$want" ||
    fail "$1 does not pin exactly the archives checksums.txt lists, by their sha256"
}

check_all_pins() { # tag version
  check_pins "$dist/homebrew/Casks/creep.rb" "$1" "$2" '(darwin|linux)_[a-z0-9]+\.tar\.gz'
  check_pins "$dist/scoop/creep.json" "$1" "$2" 'windows_[a-z0-9]+\.zip'
}

# main_state prints "new" when main has no file at path, "same" when it
# already holds this file, or "update" when it holds an older version. A
# read error counts as missing: the pull request then shows the whole file as
# new, and the maintainer sees it. The exit status decides, not the output:
# on a 404 gh still prints the error body on stdout.
main_state() { # path file
  local remote old new
  remote="$(mktemp)"
  if ! gh api -H 'Accept: application/vnd.github.raw' "repos/$repo/contents/$1?ref=main" >"$remote" 2>/dev/null; then
    echo new
    return
  fi
  if cmp -s "$remote" "$2"; then echo same; return; fi
  old="$(file_version "$remote")"
  new="$(file_version "$2")"
  test -n "$old" || fail "$repo $1 has no version; refusing to overwrite it"
  test "$old" != "$new" || fail "$repo $1 already holds $new with other content"
  test "$(printf '%s\n%s\n' "$old" "$new" | sort -V | tail -n1)" = "$new" ||
    fail "$repo $1 holds $old, newer than $new; refusing a downgrade"
  echo update
}

# commit_request prints the createCommitOnBranch request that writes each
# path=file pair on branch, whose head must still be head. Every value is
# fixed or validated (tag, 40-hex head) and the contents are base64, so the
# JSON needs no escaping.
commit_request() { # branch head path=file...
  local branch="$1" head="$2" sep="" additions="" pair
  shift 2
  for pair in "$@"; do
    additions+="$sep{\"path\":\"${pair%%=*}\",\"contents\":\"$(base64 -w0 "${pair#*=}")\"}"
    sep=,
  done
  printf '{"query":"mutation($input: CreateCommitOnBranchInput!) { createCommitOnBranch(input: $input) { commit { oid } } }",'
  printf '"variables":{"input":{"branch":{"repositoryNameWithOwner":"%s","branchName":"%s"},' "$repo" "$branch"
  printf '"expectedHeadOid":"%s","message":{"headline":"chore(packages): creep %s"},' "$head" "$tag"
  printf '"fileChanges":{"additions":[%s]}}}}\n' "$additions"
}

open_pull_request() { # path=file...
  local branch="packages/creep-$tag" head request
  head="$(gh api "repos/$repo/git/ref/heads/main" --jq .object.sha)" || fail "cannot read main of $repo"
  [[ "$head" =~ ^[0-9a-f]{40}$ ]] || fail "main of $repo is not a commit: $head"
  gh api -X POST "repos/$repo/git/refs" -f "ref=refs/heads/$branch" -f "sha=$head" --silent ||
    fail "cannot create $branch; if an earlier run left it, close its pull request, delete the branch and re-run this job"
  request="$(mktemp)"
  commit_request "$branch" "$head" "$@" >"$request"
  gh api graphql --input "$request" --jq .data.createCommitOnBranch.commit.oid
  gh api -X POST "repos/$repo/pulls" -f "head=$branch" -f base=main \
    -f "title=chore(packages): creep $tag in the Homebrew cask and Scoop manifest" \
    -f "body=The release workflow verified checksums.txt of $tag with cosign and checked that every pin is an archive of $tag it lists. Merge after the checks, package-check included, pass (ADR 0040)." \
    --jq .html_url
}

if [ "${1:-}" = --check-pins ]; then
  dist="$4"
  check_all_pins "$2" "$3"
  echo "the cask and the manifest pin the archives checksums.txt lists"
  exit 0
fi

tag="$1"
dist="$2"

if [ -z "${PACKAGE_REPOS_TOKEN:-}" ]; then
  echo "::warning::PACKAGE_REPOS_TOKEN is not set in the release environment; no pull request moves the cask and the manifest to $tag"
  exit 0
fi
if [[ "$tag" == *-* ]]; then
  echo "::notice::$tag is a prerelease; the cask and the manifest keep the last release"
  exit 0
fi
[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "$tag is not a release tag"
check_all_pins "$tag" "${tag#v}"

export GH_TOKEN="$PACKAGE_REPOS_TOKEN"
# Both files are checked before anything is written, so a refused downgrade
# opens no branch and no pull request.
changes=()
for pair in "$cask=$dist/homebrew/Casks/creep.rb" "$manifest=$dist/scoop/creep.json"; do
  state="$(main_state "${pair%%=*}" "${pair#*=}")"
  if [ "$state" = same ]; then
    echo "::notice::main already holds $tag in ${pair%%=*}"
    continue
  fi
  changes+=("$pair")
done
if [ "${#changes[@]}" -eq 0 ]; then
  exit 0
fi
open_pull_request "${changes[@]}"
