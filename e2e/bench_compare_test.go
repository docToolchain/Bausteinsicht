package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// benchCompare runs scripts/bench-compare.sh on a benchstat CSV fixture and
// returns its output and exit code.
func benchCompare(t *testing.T, fixture string, env ...string) (string, int) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}
	root := findModuleRoot(t)
	cmd := exec.Command(bash, filepath.Join(root, "scripts", "bench-compare.sh"), filepath.Join(root, "e2e", "testdata", "bench", fixture))
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GITHUB_STEP_SUMMARY=", "BENCH_WARN_PCT=", "BENCH_FAIL_PCT=")
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("running the script: %v\n%s", err, out)
	}
	return string(out), code
}

// TestBenchCompareDecidesOnTheBenchstatOutput (#653): the "Performance
// Benchmarks" job ended in `|| true` and so could never fail. The decision is a
// script that reads benchstat's CSV: a significant slowdown or growth in
// allocations beyond the threshold fails, a smaller one warns, noise passes, and
// no comparison at all is an error, not a success.
func TestBenchCompareDecidesOnTheBenchstatOutput(t *testing.T) {
	t.Run("identical code passes without a warning", func(t *testing.T) {
		out, code := benchCompare(t, "same.csv")
		if code != 0 {
			t.Fatalf("exit code %d, want 0:\n%s", code, out)
		}
		if strings.Contains(out, "::warning") || strings.Contains(out, "::error") {
			t.Errorf("no annotation expected:\n%s", out)
		}
		if !strings.Contains(out, "ModelLoad-2") {
			t.Errorf("the summary must list what was compared:\n%s", out)
		}
	})

	t.Run("a significant slowdown above the threshold fails and names the benchmark", func(t *testing.T) {
		out, code := benchCompare(t, "slower.csv")
		if code != 1 {
			t.Fatalf("exit code %d, want 1:\n%s", code, out)
		}
		if !strings.Contains(out, "::error") || !strings.Contains(out, "ModelLoad-2") || !strings.Contains(out, "+39.27%") {
			t.Errorf("the failure must name the benchmark and the change:\n%s", out)
		}
		if !strings.Contains(out, "::warning") || !strings.Contains(out, "FlattenElements-2") {
			t.Errorf("a significant +12 %% change is a warning:\n%s", out)
		}
	})

	t.Run("the threshold is a variable", func(t *testing.T) {
		if out, code := benchCompare(t, "slower.csv", "BENCH_FAIL_PCT=50"); code != 0 {
			t.Errorf("with a threshold of 50 %% the +39 %% passes, exit code %d:\n%s", code, out)
		}
	})

	t.Run("more allocations fail", func(t *testing.T) {
		out, code := benchCompare(t, "allocs.csv")
		if code != 1 || !strings.Contains(out, "allocs/op") {
			t.Errorf("exit code %d, want 1 with the metric named:\n%s", code, out)
		}
	})

	t.Run("a benchmark name with a comma is read as one field", func(t *testing.T) {
		out, code := benchCompare(t, "quoted.csv")
		if code != 1 || !strings.Contains(out, "Op/x,y-2") || !strings.Contains(out, "+37.85%") {
			t.Errorf("exit code %d, want 1 with the benchmark and its change named:\n%s", code, out)
		}
	})

	t.Run("allocations that grow from zero fail", func(t *testing.T) {
		out, code := benchCompare(t, "zero.csv")
		if code != 1 || !strings.Contains(out, "NoAlloc-2") || !strings.Contains(out, "allocs/op") {
			t.Errorf("exit code %d, want 1 with the benchmark named (benchstat shows ? when the old value is 0):\n%s", code, out)
		}
	})

	t.Run("zero allocations on both sides pass", func(t *testing.T) {
		if out, code := benchCompare(t, "zerosame.csv"); code != 0 || strings.Contains(out, "::") {
			t.Errorf("exit code %d, want 0 without annotations:\n%s", code, out)
		}
	})

	t.Run("no comparison is an error", func(t *testing.T) {
		out, code := benchCompare(t, "empty.csv")
		if code != 2 {
			t.Errorf("exit code %d, want 2:\n%s", code, out)
		}
	})
}

// TestBenchmarkWorkflowCanFail (#653): the compare step must not swallow the
// result of the comparison.
func TestBenchmarkWorkflowCanFail(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(findModuleRoot(t), ".github", "workflows", "benchmarks.yml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, bad := range []string{"|| true", "|| touch"} {
		if strings.Contains(text, bad) {
			t.Errorf("benchmarks.yml contains %q: a failing comparison would pass", bad)
		}
	}
	if !strings.Contains(text, "scripts/bench-compare.sh") {
		t.Error("benchmarks.yml must decide with scripts/bench-compare.sh")
	}
}
