package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMergeCoverage (#814): SonarCloud reads one Go coverage profile
// (coverage.out). The e2e tests run the built binary, so their coverage is a
// second profile; scripts/merge-coverage.sh adds the counts of identical blocks
// and keeps the blocks that only one profile has.
func TestMergeCoverage(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}
	root := findModuleRoot(t)
	data := filepath.Join(root, "e2e", "testdata", "coverage")
	cmd := exec.Command(bash, filepath.Join(root, "scripts", "merge-coverage.sh"), filepath.Join(data, "unit.cov"), filepath.Join(data, "e2e.cov"))
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("merge-coverage.sh: %v\n%s", err, out)
	}
	want := strings.Join([]string{
		"mode: atomic",
		"github.com/docToolchain/Bausteinsicht/cmd/bausteinsicht/main.go:7.1,9.2 2 1",
		"github.com/docToolchain/Bausteinsicht/internal/a/a.go:10.20,12.3 2 2",
		"github.com/docToolchain/Bausteinsicht/internal/a/a.go:14.2,15.10 1 1",
		"github.com/docToolchain/Bausteinsicht/internal/b/b.go:5.1,6.2 3 4",
	}, "\n") + "\n"
	if string(out) != want {
		t.Errorf("merged profile:\n%s\nwant:\n%s", out, want)
	}

	// A profile that does not exist is an error, not an empty merge.
	bad := exec.Command(bash, filepath.Join(root, "scripts", "merge-coverage.sh"), filepath.Join(data, "unit.cov"), filepath.Join(data, "missing.cov"))
	bad.Dir = root
	if err := bad.Run(); err == nil {
		t.Error("a missing profile must fail the merge")
	}
}

// TestSonarCoverageIncludesE2E (#814): the SonarCloud workflow builds the
// instrumented binary, runs the e2e tests with it and merges both profiles.
func TestSonarCoverageIncludesE2E(t *testing.T) {
	root := findModuleRoot(t)
	workflow, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "sonarcloud.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(workflow), "scripts/coverage-for-sonar.sh") {
		t.Error("sonarcloud.yml must produce coverage.out with scripts/coverage-for-sonar.sh (unit and e2e coverage)")
	}
	script, err := os.ReadFile(filepath.Join(root, "scripts", "coverage-for-sonar.sh"))
	if err != nil {
		t.Fatalf("scripts/coverage-for-sonar.sh: %v", err)
	}
	for _, want := range []string{"go build -cover", "GOCOVERDIR", "merge-coverage.sh"} {
		if !strings.Contains(string(script), want) {
			t.Errorf("coverage-for-sonar.sh lacks %q", want)
		}
	}
}

// TestCoverageSummary (#814): the job reports the coverage of the unit tests, of
// the e2e tests and of both merged, so that the three can be told apart (SonarCloud
// only shows the merged number).
func TestCoverageSummary(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not available")
	}
	root := findModuleRoot(t)
	data := filepath.Join(root, "e2e", "testdata", "coverage")
	merged := filepath.Join(t.TempDir(), "merged.out")
	mergeCmd := exec.Command(bash, filepath.Join(root, "scripts", "merge-coverage.sh"), filepath.Join(data, "unit.cov"), filepath.Join(data, "e2e.cov"))
	mergeCmd.Dir = root
	out, err := mergeCmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(merged, out, 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(bash, filepath.Join(root, "scripts", "coverage-summary.sh"), filepath.Join(data, "unit.cov"), filepath.Join(data, "e2e.cov"), merged)
	cmd.Dir = root
	summary, err := cmd.Output()
	if err != nil {
		t.Fatalf("coverage-summary.sh: %v\n%s", err, summary)
	}
	for _, want := range []string{"| unit tests | 5 | 6 | 83.3 % |", "| e2e tests | 5 | 5 | 100.0 % |", "| both merged | 8 | 8 | 100.0 % |"} {
		if !strings.Contains(string(summary), want) {
			t.Errorf("the summary lacks %q:\n%s", want, summary)
		}
	}
}
