#!/bin/sh
# The shared-volumes module: ONE implementation of per-module volume layout,
# shared by both hosts that build it:
#
#   caller                        runs in                       needs
#   ────────────────────────────  ───────────────────────────   ─────────────────
#   entrypoint.sh                 every managed container       all of it
#   `config volume sync` helper   a throwaway utility container the aliases only
#
# INTERFACE
#
#   shared_volumes_apply <mount-root> <home>
#       For every <vol_id> present under <mount-root>/<vol_id>, materializes its
#       catalogue entries inside the volume, mirrors the home layout at the
#       volume root, and links each entry into <home>. Volumes not mounted under
#       <mount-root> are skipped. Idempotent. NEVER destroys a real (non-symlink)
#       thing sitting at a link path — it keeps it and says so.
#   shared_volume_aliases <volume-root> <vol-id>
#       Only the root aliases for <vol-id>. The host-side sync needs them before
#       any container has ever started, so it calls this half on its own.
#   shared_volume_target_vol <home-relative-path>
#       Prints the owning <vol-id> when the path lies inside one of the entries,
#       or exits 1 otherwise.
#   link_or_keep <link-path> <target> [message-when-kept]
#   own <path>... / own_link <path>...
#       Primitives built on SC_OWNER.
#
#   SC_ENTRIES  the catalogue: one "<vol_id> <entry_id> <kind> <target>" per
#               line, where <kind> is dir|file and <target> is relative to the
#               home. Rendered by catalog.RenderSharedVolumesTable().
#   SC_OWNER    "uid:gid" applied to everything written, or empty to skip
#               chowning entirely.
#
# POSIX sh, not bash: the sync helper runs `sh -c` (BusyBox ash in devcontainer-utils).

own() {
  [ -n "${SC_OWNER:-}" ] || return 0
  chown "${SC_OWNER}" "$@" 2>/dev/null || true
}

own_link() {
  [ -n "${SC_OWNER:-}" ] || return 0
  chown -h "${SC_OWNER}" "$@" 2>/dev/null || true
}

# link_or_keep <link-path> <target> [message-when-kept]
#
# Keeps whatever real (non-symlink) thing already sits at <link-path>, printing
# <message-when-kept> on stderr when one is given, and returns 1. Otherwise
# creates any missing parent directories (owned by SC_OWNER), points the link at
# <target> with `ln -sfn`, and owns the link.
link_or_keep() {
  _link_path="$1"
  _link_target="$2"
  _kept_message="${3:-}"
  if [ -e "$_link_path" ] && [ ! -L "$_link_path" ]; then
    [ -n "$_kept_message" ] && echo "$_kept_message" >&2
    return 1
  fi
  _link_parent="$(dirname "$_link_path")"
  if [ ! -d "$_link_parent" ]; then
    _cur="$_link_parent"
    _top_missing=""
    while [ "$_cur" != "/" ] && [ "$_cur" != "." ] && [ ! -e "$_cur" ]; do
      _top_missing="$_cur"
      _cur="$(dirname "$_cur")"
    done
    mkdir -p "$_link_parent"
    if [ -n "$_top_missing" ] && [ -n "${SC_OWNER:-}" ]; then
      chown -hR "${SC_OWNER}" "$_top_missing" 2>/dev/null || true
    fi
  fi
  own "$_link_parent"
  ln -sfn "$_link_target" "$_link_path"
  own_link "$_link_path"
  return 0
}

# volume_alias_target <home-relative-target> <entry-id>
#
# The RELATIVE target of an entry's alias at the volume root: one "../" per
# directory level in <target>, then the flat entry id.
volume_alias_target() {
  _remaining_dir="$(dirname "$1")"
  _parent_hops=""
  while [ "$_remaining_dir" != "." ] && [ "$_remaining_dir" != "/" ]; do
    _parent_hops="../$_parent_hops"
    _remaining_dir="$(dirname "$_remaining_dir")"
  done
  printf '%s%s' "$_parent_hops" "$2"
}

# shared_volume_aliases <volume-root> <vol-id>
#
# Mirrors the home layout at <volume-root> for entries belonging to <vol-id>.
shared_volume_aliases() {
  _vol_root="$1"
  _target_vol="$2"
  echo "${SC_ENTRIES:-}" | while read -r _vol_id _entry_id _entry_kind _entry_target; do
    [ -n "$_vol_id" ] || continue
    [ "$_vol_id" = "$_target_vol" ] || continue
    link_or_keep "$_vol_root/$_entry_target" \
      "$(volume_alias_target "$_entry_target" "$_entry_id")" || :
  done
  return 0
}

# shared_volumes_apply <mount-root> <home>
#
# Processes every mounted volume under <mount-root>/<vol_id>: repairs ownership
# when its UID drifted from SC_OWNER, materializes each entry inside the volume,
# mirrors the home-shaped alias at the volume root, and links it into <home>.
shared_volumes_apply() {
  _mount_root="$1"
  _home_root="$2"
  _seen_vols=" "
  echo "${SC_ENTRIES:-}" | while read -r _vol_id _entry_id _entry_kind _entry_target; do
    [ -n "$_vol_id" ] || continue
    _vol_root="$_mount_root/$_vol_id"
    [ -d "$_vol_root" ] || continue

    case "$_seen_vols" in
      *" $_vol_id "*) ;;
      *)
        _seen_vols="${_seen_vols}$_vol_id "
        # Recursive chown only for a volume Docker just created (root-owned).
        # A volume owned by another user belongs to a container with another
        # UID: re-owning it would flip a multi-GB cache on every start and take
        # write access away from that container, so warn and leave it alone.
        if [ -n "${SC_OWNER:-}" ]; then
          _vol_owner="$(stat -c '%u:%g' "$_vol_root" 2>/dev/null || echo "${SC_OWNER}")"
          if [ "$_vol_owner" = "0:0" ]; then
            chown -hR "${SC_OWNER}" "$_vol_root" 2>/dev/null || true
          elif [ "$_vol_owner" != "${SC_OWNER}" ]; then
            echo "shared-volumes: $_vol_root is owned by $_vol_owner, not ${SC_OWNER}; leaving it untouched (writes may fail)" >&2
          fi
        fi
        ;;
    esac

    _entry_src="$_vol_root/$_entry_id"
    if [ "$_entry_kind" = "dir" ]; then
      mkdir -p "$_entry_src"
    elif [ ! -e "$_entry_src" ]; then
      : > "$_entry_src"
    fi
    # -h: a restored backup may hold a symlink here; never chown its target.
    own_link "$_entry_src"

    link_or_keep "$_vol_root/$_entry_target" \
      "$(volume_alias_target "$_entry_target" "$_entry_id")" || :

    link_or_keep "$_home_root/$_entry_target" "$_entry_src" \
      "shared-volumes: keeping existing $_home_root/$_entry_target (not a symlink); run 'devcontainer-cli config volume sync $_vol_id' to seed the volume" || :
  done
  return 0
}

# shared_volume_target_vol <home-relative-path>
#
# Prints the owning <vol_id> and exits 0 when <home-relative-path> lies inside
# one of the catalogue entries; exits 1 otherwise.
shared_volume_target_vol() {
  echo "${SC_ENTRIES:-}" | {
    while read -r _vol_id _entry_id _entry_kind _entry_target; do
      [ -n "$_entry_target" ] || continue
      case "$1" in
        "$_entry_target"|"$_entry_target"/*)
          printf '%s' "$_vol_id"
          exit 0
          ;;
      esac
    done
    exit 1
  }
}
