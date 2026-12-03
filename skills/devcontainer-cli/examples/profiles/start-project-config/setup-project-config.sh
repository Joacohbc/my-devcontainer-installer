#!/usr/bin/env bash
# when: start — runs once per container, after the project is mounted. The
# entrypoint exports DC_WORKSPACE_DIR (the project dir, /workspaces/<name>).
# Images built before that contract existed do not set it, hence the fallback.
# Keep it idempotent: a recreated container runs it again, so never overwrite
# files the user may have edited.
set -euo pipefail

project_dir="${DC_WORKSPACE_DIR:-}"
if [ -z "$project_dir" ]; then
  for dir in /workspaces/*/; do
    [ -d "$dir" ] && project_dir="${dir%/}" && break
  done
fi
if [ -z "$project_dir" ] || [ ! -w "$project_dir" ]; then
  echo "setup-project-config: no writable project dir" >&2
  exit 1
fi

if [ ! -e "$project_dir/.editorconfig" ]; then
  cat > "$project_dir/.editorconfig" <<'EOF'
root = true

[*]
charset = utf-8
end_of_line = lf
insert_final_newline = true
trim_trailing_whitespace = true
EOF
fi

if [ -f "$project_dir/.env.example" ] && [ ! -e "$project_dir/.env.local" ]; then
  cp "$project_dir/.env.example" "$project_dir/.env.local"
fi
