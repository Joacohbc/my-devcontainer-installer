#!/usr/bin/env bash
# when: build — the slow, project-independent part: install once into the image.
set -euo pipefail

uv tool install ruff
