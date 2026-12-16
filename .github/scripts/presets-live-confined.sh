# shellcheck shell=bash
# shellcheck disable=SC2154 # key_var, expect: set by doctor_args in presets-live.sh
# The confined-doctor step of presets-live.sh (#419), in its own file so each
# script stays under the 400-line cap (#680). presets-live.sh sources it only
# for confined-doctor; it defines functions and runs nothing. die,
# doctor_args and the doctor globals (expect, key_var, flag) come from
# presets-live.sh.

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
# copies of creep, presets-live.sh and the installed CLI, owned by root and
# only readable and executable by others, so the model's tool calls cannot
# swap them; $control_user owns only its empty home, its empty temp
# directory and, for gemini, the copy of GEMINI_CLI_HOME (#666 A2). The
# confined run is a plain doctor, so this file is not copied.
control_dir() {
  local own=() d
  dir="$(mktemp -d /tmp/creep-control.XXXXXX)"
  mkdir "$dir/home" "$dir/tmp"
  cp "$CREEP_BIN" "$dir/creep"
  cp "$(dirname "${BASH_SOURCE[0]}")/presets-live.sh" "$dir/presets-live.sh"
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
