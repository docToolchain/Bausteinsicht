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

report=$(awk -v warn="$warn" -v fail="$fail" '
  # csvsplit splits one CSV line into f[1..n], honouring quoted fields (a
  # sub-benchmark name such as "Op/x,y-2" contains a comma) and doubled quotes.
  function csvsplit(line, f,    n, i, c, q, cur) {
    n = 1; cur = ""; q = 0
    for (i = 1; i <= length(line); i++) {
      c = substr(line, i, 1)
      if (q) {
        if (c == "\"" && substr(line, i + 1, 1) == "\"") { cur = cur "\""; i++ }
        else if (c == "\"") { q = 0 }
        else { cur = cur c }
      } else if (c == "\"") { q = 1 }
      else if (c == ",") { f[n++] = cur; cur = "" }
      else { cur = cur c }
    }
    f[n] = cur
    return n
  }
  { sub(/\r$/, "") }
  {
    delete f
    nf = csvsplit($0, f)
  }
  # Header row of a table: ",base,,new,,,"  is the first, ",sec/op,CI,sec/op,CI,vs base,P" the second.
  f[6] == "vs base" { metric = f[2]; next }
  nf >= 7 && f[6] != "" && f[1] != "geomean" && metric != "" {
    rows++
    name = f[1]; delta = f[6]; sig = f[7]
    status = ""
    if (delta ~ /^[+-][0-9.]+%$/) {
      pct = substr(delta, 2, length(delta) - 2) + 0
      sign = substr(delta, 1, 1)
      if (sign == "+" && pct >= fail)      { status = "FAIL" }
      else if (sign == "+" && pct >= warn) { status = "warn" }
    } else if (delta == "?" && (f[4] + 0) > (f[2] + 0)) {
      # benchstat cannot give a percentage when the old value is 0 (for example 0
      # allocations before); a significant increase from there is a regression.
      delta = "0 -> " f[4]
      status = "FAIL"
    }
    if (status == "FAIL") { failed++; printf "::error title=Benchmark regression::%s %s %s (%s), limit +%s%%\n", name, metric, delta, sig, fail }
    else if (status == "warn") printf "::warning title=Benchmark slower::%s %s %s (%s)\n", name, metric, delta, sig
    shown = (delta ~ /^[+-]|^0 ->/) ? delta : "~"
    table = table sprintf("| %s | %s | %s | %s | %s |\n", name, metric, shown, sig, status == "warn" ? "warn" : status)
  }
  END {
    if (rows == 0) { print "NOCOMPARISON"; exit }
    printf "## Benchmark comparison (base vs PR, same runner)\n\n| Benchmark | Metric | Change | Significance | |\n|---|---|---|---|---|\n%s\n", table
    printf "Changes are shown only if benchstat finds them significant (p < 0.05); warning from +%s %%, failure from +%s %% (or from zero to more).\n", warn, fail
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
