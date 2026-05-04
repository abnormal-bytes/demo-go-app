#!/usr/bin/env bash
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

make generate >/dev/null

mapfile -t generated_files < <(git ls-files '*_templ.go')
if [ "${#generated_files[@]}" -eq 0 ]; then
  echo "No tracked generated files found."
  exit 0
fi

if git diff --exit-code -- "${generated_files[@]}" >/dev/null; then
  echo "Generated files are in sync."
  exit 0
fi

echo "Generated files drifted from source templates:"
git diff --name-only -- "${generated_files[@]}"
exit 1

