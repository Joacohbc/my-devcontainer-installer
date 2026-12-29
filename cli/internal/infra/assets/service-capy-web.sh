#!/bin/bash
# Serves this container's terminals and files to a browser with capy-web. The
# entrypoint runs it as devuser on every start; `service-capy-web.sh url` prints
# the address to open. It installs capy-web when it is missing, so a container
# that booted without network gets it as soon as there is one.
set -uo pipefail

INSTALLER_URL="https://raw.githubusercontent.com/Joacohbc/capy/main/install.sh"
PORT=7474
BIN="$HOME/.local/bin/capy-web"
STATE_DIR="$HOME/.local/state/capy-web-service"
TOKEN_FILE="$STATE_DIR/token"

# The token outlives restarts, so an open tab and a saved address keep working.
# It is written whole or not at all: `url` may run while the service starts.
ensure_token() {
    [ -s "$TOKEN_FILE" ] && return 0
    local tmp
    tmp="$(mktemp "$STATE_DIR/.token.XXXXXX")" || return 1
    head -c 32 /dev/urandom | od -An -vtx1 | tr -d ' \n' > "$tmp" || return 1
    ln "$tmp" "$TOKEN_FILE" 2>/dev/null || [ -s "$TOKEN_FILE" ]
    local status=$?
    rm -f "$tmp"
    return "$status"
}

install_capy_web() {
    [ -x "$BIN" ] && return 0
    echo "==> Installing capy-web"
    curl -fsSL "$INSTALLER_URL" | sh -s -- --web
}

# Listens on every interface of the container because a published port arrives
# through its network address, not through its loopback.
# stdout is dropped: capy-web prints the token there and this output is a log.
serve() {
    CAPY_WEB_TOKEN="$(cat "$TOKEN_FILE")" "$BIN" --bind 0.0.0.0 --port "$PORT" 9>&- >/dev/null
}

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

# The entrypoint starts services with bash; terminals must open the user's shell.
SHELL="$(getent passwd "$(id -un)" | cut -d: -f7)"
export SHELL
cd "${DC_WORKSPACE_DIR:-$HOME}" || cd "$HOME" || exit 1
umask 022

while true; do
    if install_capy_web; then
        serve
        echo "capy-web stopped (exit $?); starting it again" >&2
    else
        echo "capy-web could not be installed; trying again" >&2
    fi
    sleep 10
done
