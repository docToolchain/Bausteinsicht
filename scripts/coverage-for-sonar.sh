#!/usr/bin/env bash
# Produces coverage.out for SonarCloud from the unit tests and the e2e tests (#814).
#
# The e2e tests run the built binary as a separate process, so `go test
# -coverprofile` does not see their lines. This builds the binary with coverage
# instrumentation (`go build -cover`), runs the e2e tests with it
# (BAUSTEINSICHT_E2E_BIN, GOCOVERDIR), converts the raw data with `go tool covdata
# textfmt` and merges both profiles with merge-coverage.sh.
#
# usage: scripts/coverage-for-sonar.sh [OUTPUT]     (default: coverage.out)
set -euo pipefail

out=${1:-coverage.out}
root=$(git rev-parse --show-toplevel)
cd "$root"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "==> unit tests"
# The e2e package runs below, once, with the instrumented binary.
# shellcheck disable=SC2046
go test -covermode=atomic -coverprofile="$work/unit.out" $(go list ./... | grep -v '/e2e$')

# scripts/test-report-generator is a module of its own, which `go test ./...` of
# the root module does not reach; its profile has the import paths of its module,
# which end in the paths of its files in this repository.
echo "==> unit tests of scripts/test-report-generator"
(cd scripts/test-report-generator && go test -covermode=atomic -coverprofile="$work/report-generator.out" ./...)

echo "==> e2e tests with an instrumented binary"
go build -cover -o "$work/bausteinsicht-cover" ./cmd/bausteinsicht
# The language server is a binary of its own, which the e2e tests talk to over stdio.
go build -cover -o "$work/bausteinsicht-lsp-cover" ./cmd/bausteinsicht-lsp
mkdir "$work/covdata"
BAUSTEINSICHT_E2E_BIN="$work/bausteinsicht-cover" BAUSTEINSICHT_E2E_LSP_BIN="$work/bausteinsicht-lsp-cover" \
  GOCOVERDIR="$work/covdata" go test ./e2e/ -count=1
go tool covdata textfmt -i="$work/covdata" -o="$work/e2e.out"

echo "==> merge"
scripts/merge-coverage.sh "$work/unit.out" "$work/report-generator.out" "$work/e2e.out" > "$out"
# The three profiles stay available next to the merged one (the workflow keeps
# them as an artifact), and the summary tells them apart.
cat "$work/unit.out" > "$out.unit"
# (the report generator belongs to the unit profile)
grep -v "^mode:" "$work/report-generator.out" >> "$out.unit"
cp "$work/e2e.out" "$out.e2e"
summary=$(scripts/coverage-summary.sh "$out.unit" "$out.e2e" "$out")
echo "$summary"
if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
  { echo "## Coverage"; echo; echo "$summary"; } >> "$GITHUB_STEP_SUMMARY"
fi
echo "wrote $out ($(wc -l < "$out") lines)"
