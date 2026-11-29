#!/usr/bin/env bash
# Decides whether a benchmark comparison is a regression (#653).
#
# usage: bench-compare.sh BENCHSTAT_CSV
#
# BENCHSTAT_CSV is the output of `benchstat -format csv base.txt new.txt`.
# benchstat marks a change only if it is statistically significant (p < 0.05); a
# row without a change shows "~". For every significant change:
#   - slower or larger by BENCH_WARN_PCT (default 5) or more: a warning annotation;
#   - slower or larger by BENCH_FAIL_PCT (default 25) or more: an error annotation
#     and exit code 1.
# A markdown table of all rows goes to stdout and, if set, to $GITHUB_STEP_SUMMARY.
# Exit code 2: the file has no comparison at all (never a silent success).
set -u

file=${1:-}
warn=${BENCH_WARN_PCT:-5}
fail=${BENCH_FAIL_PCT:-25}
if [ -z "$file" ] || [ ! -r "$file" ]; then
  echo "::error title=Benchmarks::no benchstat output to read ('$file')"
  exit 2
fi

report=$(awk -F, -v warn="$warn" -v fail="$fail" '
  { sub(/\r$/, "") }
  # Header row of a table: ",base,,new,,,"  is the first, ",sec/op,CI,sec/op,CI,vs base,P" the second.
  $6 == "vs base" { metric = $2; next }
  NF >= 7 && $6 != "" && $1 != "geomean" && metric != "" {
    rows++
    delta = $6
    if (delta ~ /^[+-][0-9.]+%$/) {
      pct = substr(delta, 2, length(delta) - 2) + 0
      sign = substr(delta, 1, 1)
      status = ""
      if (sign == "+" && pct >= fail)      { status = "FAIL"; failed++ }
      else if (sign == "+" && pct >= warn) { status = "warn" }
      if (status == "FAIL")      printf "::error title=Benchmark regression::%s %s %s (%s), limit +%s%%\n", $1, metric, delta, $7, fail
      else if (status == "warn") printf "::warning title=Benchmark slower::%s %s %s (%s)\n", $1, metric, delta, $7
      table = table sprintf("| %s | %s | %s | %s | %s |\n", $1, metric, delta, $7, status)
    } else {
      table = table sprintf("| %s | %s | ~ | %s | |\n", $1, metric, $7)
    }
  }
  END {
    if (rows == 0) { print "NOCOMPARISON"; exit }
    printf "## Benchmark comparison (base vs PR, same runner)\n\n| Benchmark | Metric | Change | Significance | |\n|---|---|---|---|---|\n%s\n", table
    printf "Changes are shown only if benchstat finds them significant (p < 0.05); warning from +%s %%, failure from +%s %%.\n", warn, fail
    if (failed > 0) print "FAILED"
  }
' "$file")

if [ "$report" = "NOCOMPARISON" ]; then
  echo "::error title=Benchmarks::the benchstat output has no comparison; the job did not compare anything"
  exit 2
fi

printf '%s\n' "$report" | grep -v '^FAILED$'
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  printf '%s\n' "$report" | grep -v '^::' | grep -v '^FAILED$' >> "$GITHUB_STEP_SUMMARY"
fi
if printf '%s\n' "$report" | grep -q '^FAILED$'; then
  exit 1
fi
exit 0
