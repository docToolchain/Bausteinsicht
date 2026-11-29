#!/usr/bin/env bash
# Prints a markdown table with the statement coverage of Go profiles (#814).
#
# usage: coverage-summary.sh UNIT_PROFILE E2E_PROFILE MERGED_PROFILE
#
# SonarCloud shows only the merged number. This keeps the three apart: what the
# unit tests cover, what the e2e tests cover through the instrumented binary, and
# both together. A statement counts as covered if its block has a count above 0.
set -eu

if [ "$#" -ne 3 ]; then
  echo "usage: coverage-summary.sh UNIT_PROFILE E2E_PROFILE MERGED_PROFILE" >&2
  exit 2
fi

row() {
  label=$1
  file=$2
  if [ ! -r "$file" ]; then
    echo "coverage-summary.sh: cannot read $file" >&2
    exit 1
  fi
  awk -v label="$label" '
    /^mode:/ || NF == 0 { next }
    { stmts[$1] = $(NF - 1); if ($NF > 0) hit[$1] = 1 }
    END {
      total = 0; covered = 0
      for (b in stmts) { total += stmts[b]; if (b in hit) covered += stmts[b] }
      pct = total > 0 ? 100 * covered / total : 0
      printf "| %s | %d | %d | %.1f %% |\n", label, covered, total, pct
    }
  ' "$file"
}

echo "| Coverage | covered statements | statements | |"
echo "|---|---|---|---|"
row "unit tests" "$1"
row "e2e tests" "$2"
row "both merged" "$3"
