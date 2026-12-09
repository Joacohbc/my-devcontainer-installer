#!/bin/sh
# The host-side half of the shared-volumes module: the symlink pass that only
# the `config volume sync` helper runs.
#
# Loaded ON TOP of shared-volumes.sh (service/sharedvolume.go concatenates
# shared-volumes.sh + this file + the per-entry body).
#
# Inputs passed as environment by the caller:
#   SC_ENTRIES      the catalogue (read through shared_volume_target_vol)
#   ENTRY_VOL_ID    the volume ID currently being synced
#   ENTRY_TARGET    the entry's home-relative target being synced
#   ENTRY_HOST_HOME the host home an absolute link target is rewritten FROM
#   ENTRY_DEV_HOME  the container home it is rewritten TO
#
# Mounts: the target volume at /vol, the host home read-only at /host.
# POSIX sh, not bash: the helper image runs `sh -c` (BusyBox ash).

UNMATCHABLE_HOST_HOME=/nonexistent-host-home

symlink_target_is_absolute() {
  case "$(readlink "$1")" in
    /*) return 0 ;;
  esac
  return 1
}

resolve_symlink_in_source() {
  _source_link_path="$1"
  _raw_target="$(readlink "$_source_link_path")"
  _host_home="${ENTRY_HOST_HOME:-$UNMATCHABLE_HOST_HOME}"
  case "$_raw_target" in
    "$_host_home"/*) _raw_target="/host/${_raw_target#"$_host_home"/}" ;;
    /*) ;;
    *) _raw_target="$(dirname "$_source_link_path")/$_raw_target" ;;
  esac
  readlink -m "$_raw_target"
}

home_relative_path() {
  case "$1" in
    /host/*) printf '%s' "${1#/host/}" ;;
  esac
}

source_link_of() {
  _path_within_tree="${1#"$2"}"
  printf '%s' "$3/${_path_within_tree#/}"
}

repoint_at_container_home() {
  rm -rf "$1"
  ln -sfn "$ENTRY_DEV_HOME/$2" "$1"
}

replace_with_real_copy() {
  rm -rf "$1"
  cp -a "$2" "$1"
}

fix_symlink() {
  _copied_link="$1"
  _source_link="$2"
  [ -L "$_copied_link" ] || return 0
  [ -L "$_source_link" ] || return 0

  _resolved_target="$(resolve_symlink_in_source "$_source_link")"
  _shared_entry_path="$(home_relative_path "$_resolved_target")"

  if [ -n "$_shared_entry_path" ]; then
    _target_vol="$(shared_volume_target_vol "$_shared_entry_path" || true)"
    if [ -n "$_target_vol" ]; then
      # Within the same volume and a top-level entry target, relative links
      # resolve via volume aliases; for nested targets or cross-volume links,
      # repoint to $HOME.
      if [ "$_target_vol" = "${ENTRY_VOL_ID:-}" ] && ! symlink_target_is_absolute "$_source_link"; then
        case "${ENTRY_TARGET:-}" in
          */*) ;;
          *) return 0 ;;
        esac
      fi
      repoint_at_container_home "$_copied_link" "$_shared_entry_path"
      return 0
    fi
  fi

  [ -e "$_resolved_target" ] || return 0
  replace_with_real_copy "$_copied_link" "$_resolved_target"
}

fix_symlinks() {
  _copied_tree="$1"
  _source_tree="$2"
  _found_links="$(mktemp)"
  find "$_copied_tree" -type l > "$_found_links"
  while IFS= read -r _found_link; do
    fix_symlink "$_found_link" "$(source_link_of "$_found_link" "$_copied_tree" "$_source_tree")"
  done < "$_found_links"
  rm -f "$_found_links"
  return 0
}
