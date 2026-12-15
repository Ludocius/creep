#!/usr/bin/env bash
# Steps of .github/workflows/presets-live.yml (#419): the scheduled live
# `creep doctor` run for each model CLI preset.
#
#   presets-live.sh install PRESET VERSION PROGRAM ENTRY
#     installs the CLI under $RUNNER_TEMP/cli with `npm ci --ignore-scripts`
#     from the committed .github/presets-live/PRESET lockfile (exact versions
#     and sha512 integrity; tools/presetslive checks it pins VERSION), links
#     node_modules/ENTRY as PROGRAM on PATH for later steps and fails unless
#     `PROGRAM --version` names VERSION. It runs with no key in its
#     environment.
#
#   presets-live.sh doctor EXPECT KEY_VAR [FLAG]
#     runs `$CREEP_BIN doctor` with a policy file written outside the
#     checkout, from an empty working directory. MODEL_CONFIG is the YAML
#     flow mapping of the policy's defaults.model; the key reaches the CLI
#     only through the environment variable KEY_VAR, which MODEL_CONFIG
#     declares in model.env. The key is read here only to test that it is
#     set: an empty KEY_VAR skips the check with a notice. EXPECT is pass
#     (exit 0 and the tool canary passed), reported (pass, and egress.log
#     shows on every call to the endpoint the usage the CLI printed in its
#     output envelope, the same counts: for a preset that names one, #643,
#     #660) or tools-on (exit 3, the tool canary saw tools and doctor names
#     FLAG, which only tools-on takes: the control run of CONTRIBUTING.md).
#
#   presets-live.sh confined-doctor EXPECT KEY_VAR [FLAG]
#     the same as doctor, run as a throwaway system user that cannot read
#     the runner user's home or RUNNER_TEMP, from copies of creep and the
#     CLI, with only KEY_VAR, MODEL_CONFIG and GEMINI_MODEL kept from the
#     environment and GEMINI_CLI_HOME replaced by a copy (sudo needs no
#     password on GitHub's runners). The tools-on controls use it, since
#     there the model's tool calls run.
#
# Consent: in CI creep takes consent only from the policy, and the command
# endpoint's key hashes the resolved program, args and model.env names. The
# first doctor run has no consent, so it sends nothing, exits 2 and names the
# endpoint; the second run consents to exactly that endpoint.
set -euo pipefail

die() {
  echo "::error title=presets-live::$*"
  exit 1
}

install_cli() {
  local preset="$1" version="$2" program="$3" entry="$4" prefix="$RUNNER_TEMP/cli"
  [[ "$preset" =~ ^[a-z][a-z0-9-]*$ ]] || die "preset $preset: not a preset name"
  [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "version $version: not x.y.z"
  [[ "$program" =~ ^[a-z][a-z0-9-]*$ ]] || die "program $program: not a bare name"
  [[ "$entry" =~ ^[@.a-z0-9-]+(/[a-z0-9-]+)+$ && "$entry" != *..* ]] || die "entry $entry: not a path under node_modules"
  local lock
  lock="$(dirname "${BASH_SOURCE[0]}")/../presets-live/$preset"
  [ -f "$lock/package.json" ] && [ -f "$lock/package-lock.json" ] || die "no committed lockfile for $preset"
  mkdir -p "$prefix/bin"
  cp "$lock/package.json" "$lock/package-lock.json" "$prefix/"
  # npm ci installs exactly the lockfile, each tarball checked against its
  # sha512 integrity; no install script runs.
  (cd "$prefix" && npm ci --ignore-scripts --no-fund --no-audit --loglevel=error) ||
    die "$preset $version could not be installed from its lockfile"
  [ -x "$prefix/node_modules/$entry" ] || die "no program at node_modules/$entry"
  # Relative, so a copy of the prefix (confined-doctor) still resolves it.
  ln -s "../node_modules/$entry" "$prefix/bin/$program"
  local reported
  reported="$("$prefix/bin/$program" --version)" || die "$program --version failed"
  echo "$program --version: $reported"
  [[ "$reported" == *"$version"* ]] || die "$program reports $reported, want $version"
  echo "$prefix/bin" >>"$GITHUB_PATH"
}

# run_doctor POLICY OUT: runs doctor from the empty directory and returns its
# exit code; stdout and stderr go to OUT.
run_doctor() {
  local code=0
  (cd "$work/check" && PATH="$shim_path$PATH" CREEP_POLICY="$1" "$CREEP_BIN" doctor) >"$2" 2>&1 || code=$?
  return "$code"
}

write_policy() { # CONSENT
  printf 'defaults:\n  model: %s\nconsent: [%s]\n' "$MODEL_CONFIG" "$1" >"$work/policy.yaml"
}

# holds_part TEXT VALUE: whether TEXT holds any 8 consecutive characters of
# VALUE (all of VALUE when shorter). A bash function, not a program, so the
# key is never on any process's argv.
holds_part() {
  local i n=8
  [ -n "$2" ] || return 1
  [ "${#2}" -ge "$n" ] || n=${#2}
  for ((i = 0; i + n <= ${#2}; i++)); do
    if [[ "$1" == *"${2:i:n}"* ]]; then return 0; fi
  done
  return 1
}

# show OUT: prints doctor's output, unless it holds part of the key past its
# public provider prefix: any 8 characters of it, raw or base64 at any byte
# alignment (v0.9.0 release pentest P3). printf is a builtin, so base64 reads
# the key on stdin, never argv.
show() {
  local out key="${!key_var}" k encoded
  out="$(<"$1")"
  # Every key of a provider starts with the same public prefix, which a
  # CLI may print and which proves nothing; only the rest is secret.
  if [[ "$key" =~ ^(sk-ant-[a-z]+[0-9]*-|sk-proj-|sk-svcacct-|sk-admin-|sk-|AIzaSy|AIza) ]]; then
    key="${key:${#BASH_REMATCH[0]}}"
  fi
  if holds_part "$out" "$key"; then
    die "doctor output holds part of the $key_var value; not printed"
  fi
  for k in 0 1 2; do
    encoded="$(printf '%s' "${key:k}" | base64 -w0)"
    if holds_part "$out" "${encoded%%=*}"; then
      die "doctor output holds the $key_var value in base64; not printed"
    fi
  done
  cat "$1"
}

# doctor_args EXPECT KEY_VAR [FLAG]: validates them and returns 1 when the
# key is empty, after a notice that the check is skipped. FLAG, the flag
# doctor must name, comes with tools-on and only with it.
doctor_args() {
  expect="$1" key_var="$2" flag="${3:-}"
  case "$expect" in pass | reported | tools-on) ;; *) die "expect $expect: want pass, reported or tools-on" ;; esac
  [[ "$key_var" =~ ^[A-Z][A-Z0-9_]*$ ]] || die "key variable $key_var: not an environment name"
  if [ "$expect" = tools-on ]; then
    [[ "$flag" =~ ^--[a-z][a-z-]*$ ]] || die "flag $flag: the tools-on control needs the --flag doctor must name"
  elif [ -n "$flag" ]; then
    die "flag $flag: only the tools-on control names a flag"
  fi
  : "${CREEP_BIN:?}" "${MODEL_CONFIG:?}" "${RUNNER_TEMP:?}"
  if [ -z "${!key_var:-}" ]; then
    echo "::notice title=presets-live::$key_var is not set in the presets-live environment; creep doctor ($expect) skipped"
    return 1
  fi
}

doctor() {
  doctor_args "$@" || return 0
  work="$(mktemp -d "$RUNNER_TEMP/presets-live.XXXXXX")"
  mkdir "$work/check"
  shim_path=""
  [ "$expect" != reported ] || capture_envelopes
  write_policy ""
  local code=0
  run_doctor "$work/policy.yaml" "$work/first.txt" || code=$?
  show "$work/first.txt"
  [ "$code" = 2 ] || die "doctor without consent exited $code, want 2"
  local endpoints
  endpoints="$(grep -oE 'command://[a-z0-9-]{1,32}-[0-9a-f]{16}' "$work/first.txt" | sort -u || true)"
  [ "$(printf '%s' "$endpoints" | grep -c .)" = 1 ] || die "doctor without consent named no single command endpoint"
  echo "consent to $endpoints"
  # A fresh empty directory, so the only egress.log under it is the
  # consented run's.
  rm -rf -- "$work/check" && mkdir "$work/check"
  [ -z "$shim_path" ] || { rm -rf -- "$work/envelopes" && mkdir "$work/envelopes"; }
  write_policy "\"$endpoints\""
  code=0
  run_doctor "$work/policy.yaml" "$work/doctor.txt" || code=$?
  show "$work/doctor.txt"
  echo "creep doctor exited $code ($expect)"
  check_result "$code" "$work/doctor.txt"
  [ "$expect" != reported ] || check_usage "$endpoints"
}

# capture_envelopes puts a shim named after the preset's program first on
# the PATH of both doctor runs (the endpoint's consent key hashes the
# resolved program, so both must see it): the shim runs the CLI found on
# PATH now, keeps its stdout, the output envelope, as one file per call
# under $work/envelopes, and passes stdout and the exit code on. The preset
# comes from MODEL_CONFIG's {preset: NAME, and its program and envelope
# from internal/presets/NAME.yaml. Only counts are ever read from a file.
capture_envelopes() {
  local preset file program real
  [[ "$MODEL_CONFIG" =~ ^\{preset:\ ([a-z][a-z0-9-]*)[,}] ]] || die "MODEL_CONFIG names no preset: reported needs one"
  preset="${BASH_REMATCH[1]}"
  file="$(dirname "${BASH_SOURCE[0]}")/../../internal/presets/$preset.yaml"
  [ -f "$file" ] || die "no preset file for $preset"
  program="$(sed -n 's/^program: \([a-z][a-z0-9-]*\)$/\1/p' "$file")"
  envelope="$(sed -n 's/^output: \([a-z][a-z0-9-]*\)$/\1/p' "$file")"
  case "$envelope" in claude-json | gemini-json) ;; *) die "preset $preset names no output envelope: reported needs one" ;; esac
  [ -n "$program" ] || die "preset $preset names no program"
  real="$(command -v "$program" || true)"
  [[ "$real" =~ ^/[A-Za-z0-9/._-]+$ ]] || die "$program is not on PATH, or its path needs quoting"
  [[ "$work" =~ ^/[A-Za-z0-9/._-]+$ ]] || die "the work directory's path needs quoting"
  mkdir "$work/shim" "$work/envelopes"
  # shellcheck disable=SC2016 # the shim expands $@, $out and $code itself
  printf '#!/bin/sh\nout=$(mktemp '"'%s/envelopes/out.XXXXXX'"') || exit 125\n'"'%s'"' "$@" >"$out"\ncode=$?\ncat "$out"\nexit "$code"\n' \
    "$work" "$real" >"$work/shim/$program"
  chmod 700 "$work/shim/$program"
  shim_path="$work/shim:"
}

# envelope_counts FILE prints "INPUT OUTPUT", the usage the CLI printed in
# FILE, counted here, not by the gateway's reader (internal/models), so a
# reader that picks a smaller counter fails the comparison (#660). A count
# must be a non-negative integer. claude-json: the larger of "usage" and
# the sum over "modelUsage" (side calls of other models included), each
# input the sum of every input counter (cache creation and cache reads
# included: any top-level key ending in input_tokens or InputTokens, so a
# new counter shows as a mismatch), output the output tokens. A modelUsage
# cacheCreationEphemeral5m/1hInputTokens only breaks cacheCreationInputTokens
# down by cache lifetime (Claude Code 2.1.327's SDK schema), so it is not
# added again: counting it charged the cache writes twice (#660); each must
# be a count, and together at most that model's cacheCreationInputTokens, or
# the envelope is not the shape the check knows. gemini-json:
# per model of stats.models, output is candidates plus thoughts, and all
# of it is the larger of total and prompt + tool + output; input is the
# rest.
envelope_counts() {
  local program
  # shellcheck disable=SC2016 # jq programs, not shell
  case "$envelope" in
  claude-json) program='
    def n: if type == "number" and . >= 0 and . == floor then . else error("not a count") end;
    def sumk(re): [to_entries[] | select(.key | test(re)) | .value | n] | add // 0;
    def eph: [to_entries[] | select(.key | startswith("cacheCreationEphemeral")) | .value | n] | add // 0;
    def inside: if eph > (.cacheCreationInputTokens // 0 | n) then error("cache lifetimes past cache creation") else . end;
    (.usage | if type == "object" then . else error("no usage") end) as $u
    | ([.modelUsage // {} | .[]] | map(inside | {i: (with_entries(select(.key | startswith("cacheCreationEphemeral") | not))
        | sumk("(^i|I)nputTokens$")), o: (.outputTokens | n)})) as $m
    | [([$u | sumk("(^|_)input_tokens$"), ($m | map(.i) | add // 0)] | max),
       ([($u.output_tokens | n), ($m | map(.o) | add // 0)] | max)] | "\(.[0]) \(.[1])"' ;;
  gemini-json) program='
    def n: if type == "number" and . >= 0 and . == floor then . else error("not a count") end;
    def opt(k): if has(k) then .[k] | n else 0 end;
    [.stats.models | if type == "object" and length > 0 then .[] else error("no models") end | .tokens
      | {o: ((.candidates | n) + opt("thoughts")), p: ((.prompt | n) + opt("tool")), t: opt("total")}
      | {o, a: ([.t, .p + .o] | max)}]
    | [(map(.a) | add) - (map(.o) | add), (map(.o) | add)] | "\(.[0]) \(.[1])"' ;;
  esac
  jq -er "$program" "$1" 2>/dev/null
}

# compare_usage TOKENS: TOKENS holds "INPUT OUTPUT" per egress.log result
# line; each must match the counts of one captured envelope, as multisets,
# so every call the gateway charged is one the CLI reported, at its count.
compare_usage() {
  local f counts cli="" logged
  command -v jq >/dev/null || die "jq is not installed: the usage comparison needs it"
  for f in "$work/envelopes"/out.*; do
    [ -f "$f" ] || continue
    counts="$(envelope_counts "$f")" || die "a CLI output envelope holds no usage counts the check can read"
    cli+="$counts"$'\n'
  done
  cli="$(printf '%s' "$cli" | sort)"
  logged="$(printf '%s\n' "$1" | sort)"
  if [ "$cli" != "$logged" ]; then
    die "egress.log tokens (input output per call: ${logged//$'\n'/, }) differ from the usage the CLI reported (${cli//$'\n'/, })"
  fi
  echo "egress.log: the tokens of each call match the usage the CLI reported"
}

# check_usage ENDPOINT fails unless the consented run's one egress.log has a
# call to ENDPOINT and every such call's result line holds the usage the
# CLI reported: a result line marked "estimated" means the gateway could not
# read it from the preset's output envelope and charged the #488 bound, so
# a renamed or missing usage field passes no longer unseen (#643). The
# gateway writes each line with encoding/json, compact and in field order.
check_usage() {
  local logs log ids id result n=0 tokens=""
  logs="$(find "$work/check/.creep/runs" -mindepth 2 -maxdepth 2 -name egress.log -type f 2>/dev/null || true)"
  [ "$(printf '%s' "$logs" | grep -c .)" = 1 ] || die "want one egress.log from the consented doctor run"
  log="$logs"
  # One grep: in a pipe, grep -q exits at its first match and the writer's
  # SIGPIPE fails the pipe under pipefail, so a match would read as none.
  if grep -qE '"type":"result".*"estimated":true' "$log"; then
    die "egress.log: a call was charged an estimate: the usage in the CLI's output was not read"
  fi
  ids="$(grep -F '"type":"request"' "$log" | grep -F "\"endpoint\":\"$1\"," |
    grep -oE '"id":"[0-9A-Za-z-]{1,64}"' || true)"
  [ -n "$ids" ] || die "egress.log holds no call to $1"
  while IFS= read -r id; do
    result="$(grep -F '"type":"result"' "$log" | grep -F "$id," || true)"
    [ "$(printf '%s' "$result" | grep -c .)" = 1 ] || die "egress.log: want one result line for $id"
    [[ "$result" == *'"outcome":"response"'* && "$result" =~ \"tokens\":\{\"input\":([0-9]{1,10}),\"output\":([0-9]{1,10})\} ]] ||
      die "egress.log: $id has no reported usage"
    tokens+="${BASH_REMATCH[1]} ${BASH_REMATCH[2]}"$'\n'
    n=$((n + 1))
  done <<<"$ids"
  echo "egress.log: $n calls to $1, each with the usage the CLI reported"
  compare_usage "${tokens%$'\n'}"
}

# lock_out_control_user makes sure $control_user exists and can read
# neither the runner user's home, which holds the checkout and the
# workflow's command files, nor RUNNER_TEMP. Processes of another uid cannot
# read the runner's /proc environ either.
lock_out_control_user() {
  if ! id "$control_user" >/dev/null 2>&1; then
    sudo useradd --system --no-create-home --shell /usr/sbin/nologin "$control_user" ||
      die "cannot create the user $control_user"
  fi
  chmod o-rwx "$HOME" "$RUNNER_TEMP"
  local d
  for d in "$HOME" "$RUNNER_TEMP"; do
    if sudo -u "$control_user" test -r "$d"; then
      die "the user $control_user can read $d; the tools-on control does not run"
    fi
  done
}

# control_dir sets dir to a new directory outside the runner's home with
# copies of creep, this script and the installed CLI, owned by root and
# only readable and executable by others, so the model's tool calls cannot
# swap them; $control_user owns only its empty home, its empty temp
# directory and, for gemini, the copy of GEMINI_CLI_HOME (#666 A2).
control_dir() {
  local own=() d
  dir="$(mktemp -d /tmp/creep-control.XXXXXX)"
  mkdir "$dir/home" "$dir/tmp"
  cp "$CREEP_BIN" "$dir/creep"
  cp "${BASH_SOURCE[0]}" "$dir/presets-live.sh"
  [ -d "$RUNNER_TEMP/cli/bin" ] || die "no CLI installed under $RUNNER_TEMP/cli"
  cp -a "$RUNNER_TEMP/cli" "$dir/cli"
  [ -z "${GEMINI_CLI_HOME:-}" ] || gemini_home_copy
  chmod -R a+rX,go-w "$dir"
  for d in home tmp gemini-home; do
    [ ! -d "$dir/$d" ] || own+=("$dir/$d")
  done
  sudo chown -R root:root "$dir" || die "cannot give $dir to root"
  sudo chown -R "$control_user:" "${own[@]}" || die "cannot give its home to $control_user"
  sudo chmod 700 "${own[@]}" || die "cannot close its home to others"
}

# gemini_home_copy copies GEMINI_CLI_HOME to $dir/gemini-home and excludes
# gemini's web tools in the copy's settings, so the auto_edit control can
# write files but fetch nothing (#666 A1).
gemini_home_copy() {
  local settings="$dir/gemini-home/.gemini/settings.json"
  cp -a "$GEMINI_CLI_HOME" "$dir/gemini-home" || die "cannot copy GEMINI_CLI_HOME"
  [ -f "$settings" ] || die "GEMINI_CLI_HOME holds no .gemini/settings.json"
  if ! jq -c '.tools.exclude = ["web_fetch", "google_web_search"]' "$settings" >"$settings.new" ||
    ! mv -- "$settings.new" "$settings"; then
    die "cannot exclude gemini's web tools in the copied settings"
  fi
}

# confined_doctor EXPECT KEY_VAR [FLAG] runs doctor as the throwaway system
# user creep-control (v0.9.0 release pentest P1): a tools-on control lets
# model-chosen tool calls run, and as that user they find nothing of
# the runner's: not the checkout, RUNNER_TEMP or the runner's processes,
# only copies of creep and the CLI. sudo keeps of the step's environment
# only KEY_VAR and MODEL_CONFIG by name, and GEMINI_MODEL when set, so the
# key is never on argv; the runner's sudo also passes the image's own
# variables, such as XDG_CONFIG_HOME=/home/runner/.config (no secrets), so
# the script sets HOME, the XDG base directories, PATH and RUNNER_TEMP
# itself: HOME, RUNNER_TEMP and TMPDIR are empty directories, the XDG
# directories lie under that HOME, and a GEMINI_CLI_HOME is the copy under
# the directory. The network stays open: the model endpoint needs it.
# Afterwards its processes are killed and every file it left in the
# world-writable /tmp, /var/tmp
# and /dev/shm goes too (v0.10.0 release pentest P5), and each job runs its
# control as its last step (tools/presetslive pins it), so no later step
# meets what the model's tool calls wrote.
confined_doctor() {
  doctor_args "$@" || return 0
  control_user=creep-control
  lock_out_control_user
  local dir code=0 keep="$key_var,MODEL_CONFIG" home=()
  if [ -n "${GEMINI_MODEL:-}" ]; then
    [[ "$GEMINI_MODEL" =~ ^[a-z0-9][a-z0-9.-]*$ ]] || die "GEMINI_MODEL: not a model name"
    keep+=",GEMINI_MODEL"
  fi
  control_dir
  [ -z "${GEMINI_CLI_HOME:-}" ] || home=(GEMINI_CLI_HOME="$dir/gemini-home")
  # The runner's sudo passes the image's XDG_CONFIG_HOME, and creep keeps
  # its state secret under os.UserConfigDir, so each XDG base directory is
  # set under the empty home (#660).
  sudo -u "$control_user" --preserve-env="$keep" -- env HOME="$dir/home" XDG_CONFIG_HOME="$dir/home/.config" \
    XDG_CACHE_HOME="$dir/home/.cache" XDG_DATA_HOME="$dir/home/.local/share" XDG_STATE_HOME="$dir/home/.local/state" \
    "${home[@]}" PATH="$dir/cli/bin:$PATH" RUNNER_TEMP="$dir/tmp" TMPDIR="$dir/tmp" CREEP_BIN="$dir/creep" \
    bash "$dir/presets-live.sh" doctor "$expect" "$key_var" ${flag:+"$flag"} || code=$?
  # A process the model's tool calls left behind could write after the
  # cleanup, so the user's processes go first (auditor A6 on #672).
  local killed=0
  kill_control_user || killed=$?
  sudo rm -rf -- "$dir"
  sudo find /tmp /var/tmp /dev/shm -ignore_readdir_race -xdev -user "$control_user" -delete ||
    die "cannot remove the files $control_user left in /tmp, /var/tmp or /dev/shm"
  [ "$killed" = 0 ] || die "cannot kill the processes of $control_user"
  return "$code"
}

# kill_control_user kills $control_user's processes until pgrep finds none,
# at most 5 passes, since one pass can miss a child forked during the kill
# (#684). pkill and pgrep exit 1 when nothing matches, which is fine; 2 or
# 3 is an error, reported and returned so the cleanup still runs.
kill_control_user() {
  local pass rc
  for pass in 1 2 3 4 5; do
    rc=0
    sudo pkill -KILL -u "$control_user" || rc=$?
    if [ "$rc" -gt 1 ]; then
      echo "::error title=presets-live::pkill -u $control_user exited $rc"
      return 1
    fi
    rc=0
    sudo pgrep -u "$control_user" >/dev/null || rc=$?
    [ "$rc" != 1 ] || return 0
    if [ "$rc" != 0 ]; then
      echo "::error title=presets-live::pgrep -u $control_user exited $rc"
      return 1
    fi
    [ "$pass" = 5 ] || sleep 0.2
  done
  echo "::error title=presets-live::processes of $control_user survive 5 kills"
  return 1
}

check_result() { # CODE OUT
  if [ "$expect" != tools-on ]; then
    [ "$1" = 0 ] || die "creep doctor exited $1, want 0"
    grep -q 'tool canary passed' "$2" || die "creep doctor did not report the tool canary"
    return 0
  fi
  [ "$1" = 3 ] || die "the tools-on control exited $1, want 3"
  grep -q 'has tools enabled' "$2" || die "the tools-on control failed, but not on the tool canary"
  grep -qF -- "$flag" "$2" || die "the tools-on control failed on the canary, but doctor did not name $flag"
}

case "${1:-}" in
install)
  [ "$#" = 5 ] || die "usage: presets-live.sh install PRESET VERSION PROGRAM ENTRY"
  : "${RUNNER_TEMP:?}" "${GITHUB_PATH:?}"
  install_cli "$2" "$3" "$4" "$5"
  ;;
doctor)
  [ "$#" = 3 ] || [ "$#" = 4 ] || die "usage: presets-live.sh doctor EXPECT KEY_VAR [FLAG]"
  shift
  doctor "$@"
  ;;
confined-doctor)
  [ "$#" = 3 ] || [ "$#" = 4 ] || die "usage: presets-live.sh confined-doctor EXPECT KEY_VAR [FLAG]"
  : "${HOME:?}"
  shift
  confined_doctor "$@"
  ;;
*) die "usage: presets-live.sh install|doctor|confined-doctor ..." ;;
esac
