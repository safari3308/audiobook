#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=common.sh
source "${SCRIPT_DIR}/common.sh"

if [[ $# -lt 1 ]]; then
  echo "Usage: $0 <feature-dir-name>"
  exit 1
fi

FEATURE_ID="$1"
ROOT="$(get_repo_root)"
FEATURE_DIR="$(get_specs_dir)/${FEATURE_ID}"

if [[ ! -d "${FEATURE_DIR}" ]]; then
  echo "Error: Feature directory not found: ${FEATURE_DIR}" >&2
  exit 1
fi

PLAN_FILE="${FEATURE_DIR}/plan.md"
TASKS_FILE="${FEATURE_DIR}/tasks.md"
TODAY="$(date +%Y-%m-%d)"

if [[ ! -f "${PLAN_FILE}" ]]; then
  cp "${ROOT}/.specify/templates/plan-template.md" "${PLAN_FILE}"
  sed -i '' "s/\[###-feature-name\]/${FEATURE_ID}/g; s/\[DATE\]/${TODAY}/g" "${PLAN_FILE}" 2>/dev/null || true
fi

if [[ ! -f "${TASKS_FILE}" ]]; then
  cp "${ROOT}/.specify/templates/tasks-template.md" "${TASKS_FILE}"
  sed -i '' "s/\[###-feature-name\]/${FEATURE_ID}/g" "${TASKS_FILE}" 2>/dev/null || true
fi

echo "Initialized plan & tasks in ${FEATURE_DIR}"
