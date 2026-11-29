#!/usr/bin/env bash
# Merges Go coverage profiles into one (#814).
#
# usage: merge-coverage.sh PROFILE [PROFILE...] > merged.out
#
# The unit tests and the e2e tests (the built binary, run with GOCOVERDIR and
# converted with `go tool covdata textfmt`) write separate profiles. SonarCloud
# reads one. A block that several profiles contain gets the sum of their counts,
# a block that only one has is kept. The result has one "mode: atomic" header and
# is sorted, so the same inputs give the same file.
set -eu

if [ "$#" -lt 1 ]; then
  echo "usage: merge-coverage.sh PROFILE [PROFILE...]" >&2
  exit 2
fi
for f in "$@"; do
  if [ ! -r "$f" ]; then
    echo "merge-coverage.sh: cannot read $f" >&2
    exit 1
  fi
done

echo "mode: atomic"
# A line is "<file>:<start>,<end> <statements> <count>".
cat "$@" | awk '
  /^mode:/ || NF == 0 { next }
  { count = $NF; $NF = ""; sub(/ $/, ""); sum[$0] += count }
  END { for (block in sum) printf "%s %d\n", block, sum[block] }
' | LC_ALL=C sort
