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
#   presets-live.sh doctor EXPECT KEY_VAR
#     runs `$CREEP_BIN doctor` with a policy file written outside the
#     checkout, from an empty working directory. MODEL_CONFIG is the YAML
#     flow mapping of the policy's defaults.model; the key reaches the CLI
#     only through the environment variable KEY_VAR, which MODEL_CONFIG
#     declares in model.env. The key is read here only to test that it is
#     set: an empty KEY_VAR skips the check with a notice. EXPECT is pass
#     (exit 0 and the tool canary passed), reported (pass, and egress.log
#     shows the CLI's own usage on every call to the endpoint: for a preset
#     that names an output envelope, #643) or tools-on (exit 3 and the tool
#     canary saw tools: the control run of CONTRIBUTING.md).
#
#   presets-live.sh confined-doctor EXPECT KEY_VAR
#     the same as doctor, run as a throwaway system user that cannot read
#     the runner user's home or RUNNER_TEMP, from copies of creep and the
#     CLI, with only KEY_VAR and MODEL_CONFIG kept from the environment
#     (sudo needs no password on GitHub's runners). The codex tools-on
#     control uses it, since there the model's tool calls run.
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
  (cd "$work/check" && CREEP_POLICY="$1" "$CREEP_BIN" doctor) >"$2" 2>&1 || code=$?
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

# doctor_args EXPECT KEY_VAR: validates both and returns 1 when the key is
# empty, after a notice that the check is skipped.
doctor_args() {
  expect="$1" key_var="$2"
  case "$expect" in pass | reported | tools-on) ;; *) die "expect $expect: want pass, reported or tools-on" ;; esac
  [[ "$key_var" =~ ^[A-Z][A-Z0-9_]*$ ]] || die "key variable $key_var: not an environment name"
  : "${CREEP_BIN:?}" "${MODEL_CONFIG:?}" "${RUNNER_TEMP:?}"
  if [ -z "${!key_var:-}" ]; then
    echo "::notice title=presets-live::$key_var is not set in the presets-live environment; creep doctor ($expect) skipped"
    return 1
  fi
}

doctor() {
  doctor_args "$1" "$2" || return 0
  work="$(mktemp -d "$RUNNER_TEMP/presets-live.XXXXXX")"
  mkdir "$work/check"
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
  write_policy "\"$endpoints\""
  code=0
  run_doctor "$work/policy.yaml" "$work/doctor.txt" || code=$?
  show "$work/doctor.txt"
  echo "creep doctor exited $code ($expect)"
  check_result "$code" "$work/doctor.txt"
  [ "$expect" != reported ] || check_usage "$endpoints"
}

# check_usage ENDPOINT fails unless the consented run's one egress.log has a
# call to ENDPOINT and every such call's result line holds the usage the
# CLI reported: a result line marked "estimated" means the gateway could not
# read it from the preset's output envelope and charged the #488 bound, so
# a renamed or missing usage field passes no longer unseen (#643). The
# gateway writes each line with encoding/json, compact and in field order.
check_usage() {
  local logs log ids id result n=0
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
    [[ "$result" == *'"outcome":"response"'* && "$result" == *'"tokens":{'* ]] || die "egress.log: $id has no reported usage"
    n=$((n + 1))
  done <<<"$ids"
  echo "egress.log: $n calls to $1, each with the usage the CLI reported"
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

# control_dir sets dir to a new directory outside the runner's home, owned
# by $control_user, with copies of creep, this script and the installed
# CLI, an empty home and an empty temp directory.
control_dir() {
  dir="$(mktemp -d /tmp/creep-control.XXXXXX)"
  mkdir "$dir/home" "$dir/tmp"
  cp "$CREEP_BIN" "$dir/creep"
  cp "${BASH_SOURCE[0]}" "$dir/presets-live.sh"
  [ -d "$RUNNER_TEMP/cli/bin" ] || die "no CLI installed under $RUNNER_TEMP/cli"
  cp -a "$RUNNER_TEMP/cli" "$dir/cli"
  sudo chown -R "$control_user:" "$dir" || die "cannot give $dir to $control_user"
}

# confined_doctor EXPECT KEY_VAR runs doctor as the throwaway system user
# creep-control (v0.9.0 release pentest P1): the codex tools-on control
# lets model-chosen tool calls run, and as that user they find nothing of
# the runner's: not the checkout, RUNNER_TEMP or the runner's processes,
# only copies of creep and the CLI. sudo resets the environment and keeps
# only KEY_VAR and MODEL_CONFIG by name, so the key is never on argv; HOME
# and RUNNER_TEMP are empty directories. The network stays open: the model
# endpoint needs it.
confined_doctor() {
  doctor_args "$1" "$2" || return 0
  control_user=creep-control
  lock_out_control_user
  local dir code=0
  control_dir
  sudo -u "$control_user" --preserve-env="$key_var,MODEL_CONFIG" -- env HOME="$dir/home" PATH="$dir/cli/bin:$PATH" \
    RUNNER_TEMP="$dir/tmp" CREEP_BIN="$dir/creep" bash "$dir/presets-live.sh" doctor "$expect" "$key_var" || code=$?
  sudo rm -rf -- "$dir"
  return "$code"
}

check_result() { # CODE OUT
  if [ "$expect" != tools-on ]; then
    [ "$1" = 0 ] || die "creep doctor exited $1, want 0"
    grep -q 'tool canary passed' "$2" || die "creep doctor did not report the tool canary"
    return 0
  fi
  [ "$1" = 3 ] || die "the tools-on control exited $1, want 3"
  grep -q 'has tools enabled' "$2" || die "the tools-on control failed, but not on the tool canary"
}

case "${1:-}" in
install)
  [ "$#" = 5 ] || die "usage: presets-live.sh install PRESET VERSION PROGRAM ENTRY"
  : "${RUNNER_TEMP:?}" "${GITHUB_PATH:?}"
  install_cli "$2" "$3" "$4" "$5"
  ;;
doctor)
  [ "$#" = 3 ] || die "usage: presets-live.sh doctor EXPECT KEY_VAR"
  doctor "$2" "$3"
  ;;
confined-doctor)
  [ "$#" = 3 ] || die "usage: presets-live.sh confined-doctor EXPECT KEY_VAR"
  : "${HOME:?}"
  confined_doctor "$2" "$3"
  ;;
*) die "usage: presets-live.sh install|doctor|confined-doctor ..." ;;
esac
