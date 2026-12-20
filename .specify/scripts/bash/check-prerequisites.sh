#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=common.sh
source "${SCRIPT_DIR}/common.sh"

ROOT="$(get_repo_root)"
CONSTITUTION="${ROOT}/.specify/memory/constitution.md"

echo "Repo root: ${ROOT}"
echo "Current branch: $(get_current_branch)"
[[ -f "${CONSTITUTION}" ]] && echo "Constitution: OK (${CONSTITUTION})" || echo "Constitution: MISSING"
command -v go >/dev/null && echo "Go: $(go version)" || echo "Go: NOT FOUND"
command -v node >/dev/null && echo "Node: $(node --version)" || echo "Node: NOT FOUND"
command -v ffmpeg >/dev/null && echo "FFmpeg: OK" || echo "FFmpeg: NOT FOUND"
