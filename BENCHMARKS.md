# Performance Benchmarks

Bausteinsicht benchmarks critical code paths to detect performance regressions and track optimization opportunities across releases.

## Quick Start

Run benchmarks locally:

```bash
go test ./internal/benchmarks -bench=. -benchmem -benchtime=5s
```

This runs all benchmarks with memory allocation stats (`-benchmem`), executing each for at least 5 seconds to stabilize results.

## Reference Numbers (Linux 2.9GHz)

Reference numbers of a developer machine (from `benchmarks/main.txt`). They show what the benchmarks measure and the order of magnitude; the CI job does **not** compare against them, because numbers of another machine say nothing about the CI runner (#653):

| Benchmark | Time/op | Allocs/op | Notes |
|-----------|---------|-----------|-------|
| ModelLoad (100 elems) | 474μs | 1,348 | JSONC parsing + JSON unmarshal |
| ModelLoadLarge (500 elems) | 2.6ms | 6,556 | Stress test: linear scaling |
| ModelValidation (100 elems) | 214μs | 631 | Full validation pipeline |
| ModelValidationLarge (500 elems) | 1.4ms | 3,796 | Scales linearly with elements |
| FlattenElements (100 elems) | 29.5μs | 111 | Recursive hierarchy traversal |
| DiagramFormatView (50 elems) | 45.9μs | 172 | C4 diagram generation |
| TableExportMarkdown | 59.6μs | 227 | Markdown table rendering |
| TableExportAsciidoc | 62.5μs | 227 | AsciiDoc table rendering |
| RoundTripJSON | 764μs | 1,560 | Marshal + unmarshal cycle |
| FileWrite (100 elems) | 476μs | 229 | Save to disk |
| FileRead (100 elems) | 1.8ms | 1,454 | Load from disk (I/O bound) |
| ValidateAndFlatten (100 elems) | 263μs | 742 | Combined operation |

**Hardware**: Intel Pentium G4400T @ 2.9GHz (developer machine)

**Go Version**: 1.26+ (from go.mod)

## CI Integration

The workflow `.github/workflows/benchmarks.yml` ("Performance Benchmarks"):

### On Every PR
- Runs the benchmarks of the base branch and of the PR **in the same job on the same runner, in turns** (3 rounds of 2 samples each, 6 samples per benchmark and side). There is no stored baseline.
- Compares them with `benchstat -format csv`; `scripts/bench-compare.sh` decides on the result:
  - benchstat marks a change only if it is statistically significant (p < 0.05); `~` means "no difference found".
  - A significant change of **+5 % or more** (time, `B/op` or `allocs/op`) is a warning annotation and a row in the job summary.
  - A significant change of **+25 % or more** is an error annotation and **fails the job**.
  - Thresholds: `BENCH_WARN_PCT` and `BENCH_FAIL_PCT` in the workflow.
  - A comparison that has no result at all fails the job (it never passes silently).
- The check is **not required** for merging. A red check has to be looked at first: the annotation names the benchmark and the change for a regression, but the job can also be red because no comparison was produced (exit code 2, "no comparison") or an earlier step failed (build, benchmark run). Only a confirmed regression has to be explained: optimize it, or justify it in the PR ("Regression is acceptable because ..."); then the PR may be merged.

### On Every Push to Main
- Runs the benchmarks (3 rounds of 2 samples) and keeps the result as the artifact `benchmarks-<sha>` (90 days), as a history. Nothing is committed: `main` is protected, and a baseline from an earlier run would be from a different runner.

### Why not a hard 5 % gate?
Shared runners are noisy. Two runs of the same code, 6 samples each, showed ±26 % spread for `ModelLoad` and a geometric mean of **+10.7 %** for identical code. A 5 % gate on time would fail at random. `allocs/op` and `B/op` are deterministic (0 % spread), so a rise there is a reliable signal. The time threshold of 25 % together with benchstat's significance test catches real regressions and keeps false alarms rare; a red check can be re-run.

## Regression Interpretation

A regression of 5 % or more (a warning) indicates:

### Likely Causes (Investigate)
- Added complexity to hot path (e.g., extra validation loop)
- Inefficient data structure (e.g., repeated map lookups)
- Missed optimization (e.g., allocation that could be pooled)

### False Positives (Common)
- **Variance**: Benchmarks on a shared runner vary by 10-25 %; re-run the job and run locally to confirm
- **Hardware differences**: the reference numbers above are from another machine than the CI runner
- **Go GC variance**: Garbage collection timing can shift results ±10%

### Response Strategy

If a PR shows a warning or fails the check:

1. **Run locally** — confirm on your machine:
   ```bash
   go test ./internal/benchmarks -bench=BenchmarkModelLoad -benchmem
   ```

2. **Profile if real** — use pprof to locate bottleneck:
   ```bash
   go test -cpuprofile=cpu.prof -bench=BenchmarkModelLoad ./internal/benchmarks
   go tool pprof cpu.prof
   ```

3. **Optimize or justify** — either:
   - Optimize: reduce allocations, cache results, etc.
   - Justify: "Regression is acceptable because [reason]" in PR comment

4. **Re-run**: After optimization, re-run benchmarks:
   ```bash
   go test ./internal/benchmarks -bench=. -benchmem
   ```

## Adding New Benchmarks

When optimizing or adding features, add benchmarks for:

### Hot Paths (Required)
- Model loading and validation (frequent operation)
- Sync detection and apply (critical for interactive use)
- Export rendering (user-facing latency)

### Less Critical (Optional)
- File I/O (system-dependent, hard to optimize)
- Table formatting (fast enough that optimizations rarely matter)

### Benchmark Template

```go
// BenchmarkNewOperation benchmarks the new operation
func BenchmarkNewOperation(b *testing.B) {
	setup := prepareTestData()  // Do setup outside the timer
	
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		NewOperation(setup)
	}
}
```

**Guidelines:**
- All setup happens before `b.ResetTimer()`
- Only timed code goes inside the loop
- Use `-benchmem` to identify allocations
- Test both typical (100 elem) and stress (500 elem) cases

## Performance SLOs

Target runtimes per operation:

| Operation | SLO | Status |
|-----------|-----|--------|
| Model load | <1ms for 100 elems | ✅ 474μs |
| Model validation | <500μs for 100 elems | ✅ 214μs |
| Diagram export | <100μs per view | ✅ 46μs |
| Table export | <100μs | ✅ 60μs |
| File I/O | No hard SLO (system-dependent) | ℹ️ 1-2ms |

All SLOs met on the reference numbers.

## Optimization Opportunities

### Known Hot Paths (Priority)
1. **Model validation** — currently 214μs for 100 elems; recursive descent could be optimized with concurrent validation
2. **File I/O** — 1.8ms for read is I/O-bound; use memory-mapped files for very large models (>1000 elems)
3. **JSON marshaling** — 474μs; struct tags could be optimized or replaced with manual serialization for critical paths

### Investigation Needed
- Allocation rate: 1,348 allocations for 100-elem model suggests opportunity for pooling
- GC pressure: Benchmarks run ~7,700 iterations without issue; GC not a bottleneck

## Regression Detection in CI

GitHub Actions workflow (`.github/workflows/benchmarks.yml`) runs on every PR:

```
1. Run the benchmarks of the base branch and of the PR in turns, on the same runner
2. Run `benchstat -format csv` to compare the two
3. scripts/bench-compare.sh: table in the job summary, warning from +5 %, failure from +25 %
```

**Note**: The check is not required for merging: a red check means a significant regression that has to be explained, and the PR can still merge with a justification (performance is secondary to correctness). A green check means the benchmarks were compared and no large regression was found (see "CI Integration").

## Further Reading

- [Go Benchmarking Guide](https://pkg.go.dev/testing#hdr-Benchmarks)
- [benchstat Documentation](https://github.com/golang/perf/tree/master/cmd/benchstat)
- [Performance Analysis Debugging](https://www.brendangregg.com/profiling.html) (Brendan Gregg)
