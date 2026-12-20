#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=common.sh
source "${SCRIPT_DIR}/common.sh"

usage() {
  echo "Usage: $0 <short-kebab-name> [issue-number]"
  exit 1
}

[[ $# -ge 1 ]] || usage

SHORT_NAME="$1"
ISSUE_ID="${2:-}"
ROOT="$(get_repo_root)"
SPECS_DIR="$(get_specs_dir)"
NUM="$(next_feature_number)"
FEATURE_ID="${NUM}-${SHORT_NAME}"
FEATURE_DIR="${SPECS_DIR}/${FEATURE_ID}"

mkdir -p "${FEATURE_DIR}"

SPEC_FILE="${FEATURE_DIR}/spec.md"
if [[ ! -f "${SPEC_FILE}" ]]; then
  cp "${ROOT}/.specify/templates/spec-template.md" "${SPEC_FILE}"
  TODAY="$(date +%Y-%m-%d)"
  sed -i '' "s/\[###-feature-name\]/${FEATURE_ID}/g; s/\[DATE\]/${TODAY}/g; s/\[ISSUE_ID\]/${ISSUE_ID:-TBD}/g" "${SPEC_FILE}" 2>/dev/null || true
fi

echo "Created feature spec workspace: ${FEATURE_DIR}"
echo "Next: fill out ${SPEC_FILE}, then run .specify/scripts/bash/setup-plan.sh ${FEATURE_ID}"
