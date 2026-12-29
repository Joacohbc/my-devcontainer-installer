#!/bin/bash
# Serves this container's terminals and files to a browser with capy-web. The
# entrypoint runs it as devuser on every start; `service-capy-web.sh url` prints
# the address to open. It installs capy-web when it is missing, so a container
# that booted without network gets it as soon as there is one.
set -uo pipefail

INSTALLER_URL="https://raw.githubusercontent.com/Joacohbc/capy/main/install.sh"
INSTALL_TIMEOUT_SECONDS=900
RETRY_SECONDS=10
MAX_RETRY_SECONDS=900
PORT=7474
BIN="$HOME/.local/bin/capy-web"
STATE_DIR="$HOME/.local/state/capy-web-service"
TOKEN_FILE="$STATE_DIR/token"
INSTALLED_MARKER="$STATE_DIR/installed"
child=""

# The token outlives restarts, so an open tab and a saved address keep working.
# The lock is there because `url` may run while the service starts.
ensure_token() (
    exec 8> "$STATE_DIR/token.lock"
    flock 8 || exit 1
    [ -s "$TOKEN_FILE" ] && exit 0
    if head -c 32 /dev/urandom | od -An -vtx1 | tr -d ' \n' > "$TOKEN_FILE.new"; then
        mv -f "$TOKEN_FILE.new" "$TOKEN_FILE"
    else
        rm -f "$TOKEN_FILE.new"
        exit 1
    fi
)

# Waits for a command in the background, so a signal to this script is handled at
# once. The command must not inherit the lock: capyd outlives this service.
run_child() {
    "$@" 9>&- &
    child=$!
    wait "$child"
    local status=$?
    child=""
    return "$status"
}

stop() {
    [ -z "$child" ] || kill "$child" 2>/dev/null
    exit 0
}

# The marker, and not the binary, says the install is complete: the installer
# writes capyd and the UI after capy-web and may be interrupted in between.
install_capy_web() {
    [ -e "$INSTALLED_MARKER" ] && [ -x "$BIN" ] && return 0
    echo "==> Installing capy-web"
    # shellcheck disable=SC2016
    run_child timeout "$INSTALL_TIMEOUT_SECONDS" bash -o pipefail -c \
        'curl -fsSL --connect-timeout 15 "$1" | sh -s -- --web' _ "$INSTALLER_URL" || return 1
    : > "$INSTALLED_MARKER"
}

# Listens on every interface of the container because a published port arrives
# through its network address, not through its loopback.
# stdout is dropped: capy-web prints the token there and this output is a log.
serve() {
    CAPY_WEB_TOKEN="$(cat "$TOKEN_FILE")" run_child "$BIN" --bind 0.0.0.0 --port "$PORT" >/dev/null
}

if [ "$(id -u)" -eq 0 ]; then
    echo "capy-web runs as devuser, not as root; from the host use 'devcontainer-cli agent exec -- $0 ${1:-}'" >&2
    exit 1
fi

umask 077
mkdir -p "$STATE_DIR"
ensure_token || { echo "capy-web: could not create $TOKEN_FILE" >&2; exit 1; }

case "${1:-}" in
    url)
        printf 'http://127.0.0.1:%s/#token=%s\n' "$PORT" "$(cat "$TOKEN_FILE")"
        exit 0
        ;;
    "") ;;
    *) echo "usage: $(basename "$0") [url]" >&2; exit 2 ;;
esac

exec 9> "$STATE_DIR/lock"
flock -n 9 || { echo "capy-web is already running; '$0 url' prints its address"; exit 0; }
trap stop TERM INT

# Terminals inherit this environment: they must open the user's shell, not the
# bash the entrypoint starts services with, and are not in the service phase.
SHELL="$(getent passwd "$(id -un)" | cut -d: -f7)"
export SHELL
cd "${DC_WORKSPACE_DIR:-$HOME}" || cd "$HOME" || exit 1
unset DC_WORKSPACE_DIR DC_WORKSPACE DC_SCRIPT_PHASE
umask 022

# Failed installs wait longer each time: every attempt spends GitHub's hourly
# request limit, which the whole network shares.
install_wait=$RETRY_SECONDS
while true; do
    if install_capy_web; then
        install_wait=$RETRY_SECONDS
        serve
        echo "capy-web stopped (exit $?); starting it again" >&2
        run_child sleep "$RETRY_SECONDS"
    else
        echo "capy-web could not be installed; trying again in ${install_wait}s" >&2
        run_child sleep "$install_wait"
        install_wait=$((install_wait * 2))
        [ "$install_wait" -le "$MAX_RETRY_SECONDS" ] || install_wait=$MAX_RETRY_SECONDS
    fi
done
