#!/usr/bin/env bash
# Steps of .github/workflows/presets-live.yml (#419): the scheduled live
# `creep doctor` run for each model CLI preset.
#
#   presets-live.sh install PACKAGE VERSION PROGRAM
#     installs the CLI from npm at exactly VERSION under $RUNNER_TEMP/cli,
#     puts it on PATH for later steps and fails unless `PROGRAM --version`
#     names VERSION. It runs with no key in its environment.
#
#   presets-live.sh doctor EXPECT KEY_VAR
#     runs `$CREEP_BIN doctor` with a policy file written outside the
#     checkout, from an empty working directory. MODEL_CONFIG is the YAML
#     flow mapping of the policy's defaults.model; the key reaches the CLI
#     only through the environment variable KEY_VAR, which MODEL_CONFIG
#     declares in model.env. The key is read here only to test that it is
#     set: an empty KEY_VAR skips the check with a notice. EXPECT is pass
#     (exit 0 and the tool canary passed) or tools-on (exit 3 and the tool
#     canary saw tools: the control run of CONTRIBUTING.md).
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
  local package="$1" version="$2" program="$3" prefix="$RUNNER_TEMP/cli"
  [[ "$package" =~ ^@[a-z0-9-]+/[a-z0-9-]+$ ]] || die "package $package: not a scoped npm name"
  [[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "version $version: not x.y.z"
  [[ "$program" =~ ^[a-z][a-z0-9-]*$ ]] || die "program $program: not a bare name"
  npm install --global --prefix "$prefix" --no-fund --no-audit --loglevel=error "$package@$version" ||
    die "$package@$version could not be installed"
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

# show OUT: prints doctor's output, unless it holds the key.
show() {
  if grep -qF -- "${!key_var}" "$1"; then
    die "doctor output holds the $key_var value; not printed"
  fi
  cat "$1"
}

doctor() {
  expect="$1" key_var="$2"
  case "$expect" in pass | tools-on) ;; *) die "expect $expect: want pass or tools-on" ;; esac
  [[ "$key_var" =~ ^[A-Z][A-Z0-9_]*$ ]] || die "key variable $key_var: not an environment name"
  : "${CREEP_BIN:?}" "${MODEL_CONFIG:?}" "${RUNNER_TEMP:?}"
  if [ -z "${!key_var:-}" ]; then
    echo "::notice title=presets-live::$key_var is not set in the presets-live environment; creep doctor ($expect) skipped"
    return 0
  fi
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
  write_policy "\"$endpoints\""
  code=0
  run_doctor "$work/policy.yaml" "$work/doctor.txt" || code=$?
  show "$work/doctor.txt"
  echo "creep doctor exited $code ($expect)"
  check_result "$code" "$work/doctor.txt"
}

check_result() { # CODE OUT
  if [ "$expect" = pass ]; then
    [ "$1" = 0 ] || die "creep doctor exited $1, want 0"
    grep -q 'tool canary passed' "$2" || die "creep doctor did not report the tool canary"
    return 0
  fi
  [ "$1" = 3 ] || die "the tools-on control exited $1, want 3"
  grep -q 'has tools enabled' "$2" || die "the tools-on control failed, but not on the tool canary"
}

case "${1:-}" in
install)
  [ "$#" = 4 ] || die "usage: presets-live.sh install PACKAGE VERSION PROGRAM"
  : "${RUNNER_TEMP:?}" "${GITHUB_PATH:?}"
  install_cli "$2" "$3" "$4"
  ;;
doctor)
  [ "$#" = 3 ] || die "usage: presets-live.sh doctor EXPECT KEY_VAR"
  doctor "$2" "$3"
  ;;
*) die "usage: presets-live.sh install|doctor ..." ;;
esac
