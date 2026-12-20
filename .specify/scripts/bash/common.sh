#!/usr/bin/env bash
set -euo pipefail

get_repo_root() {
  if git rev-parse --show-toplevel >/dev/null 2>&1; then
    git rev-parse --show-toplevel
  else
    cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd
  fi
}

get_current_branch() {
  if git rev-parse --abbrev-ref HEAD >/dev/null 2>&1; then
    git rev-parse --abbrev-ref HEAD
  else
    echo "main"
  fi
}

get_specs_dir() {
  local root
  root="$(get_repo_root)"
  echo "${root}/specs"
}

next_feature_number() {
  local specs_dir max=0 num
  specs_dir="$(get_specs_dir)"
  if [[ -d "${specs_dir}" ]]; then
    for d in "${specs_dir}"/[0-9][0-9][0-9]-*; do
      [[ -d "$d" ]] || continue
      num="${d##*/}"
      num="${num%%-*}"
      num=$((10#$num))
      if (( num > max )); then
        max=$num
      fi
    done
  fi
  printf "%03d" $((max + 1))
}
