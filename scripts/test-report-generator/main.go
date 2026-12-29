// Package main implements a test report generator that parses go test JSON output
// and coverage.out files to create comprehensive test and coverage reports.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
)

// exit ends the process; tests replace it.
var exit = os.Exit

func main() {
	exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

// run is main with its inputs and outputs as arguments; it returns the exit code.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("test-report-generator", flag.ContinueOnError)
	flags.SetOutput(stderr)

	// Regular report flags
	coverageFile := flags.String("coverage", "", "Path to coverage.out file (from go test -coverprofile)")
	previousReport := flags.String("previous", "", "Path to previous report.json for trend comparison")
	outputFormat := flags.String("format", "json", "Output format: json, markdown, html")
	slowThreshold := flags.Float64("slow-threshold", 2.0, "Performance regression threshold (x times average)")
	sourceRoot := flags.String("source-root", ".", "Root directory to resolve source file paths")

	// Merge mode flags
	mergeMode := flags.Bool("merge", false, "Merge multiple OS reports into one HTML report")
	reportLinux := flags.String("report-linux", "", "Path to Linux JSON report")
	reportWindows := flags.String("report-windows", "", "Path to Windows JSON report")
	reportMacos := flags.String("report-macos", "", "Path to macOS JSON report")

	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	// Handle merge mode
	if *mergeMode {
		if err := runMerge(stdout, *reportLinux, *reportWindows, *reportMacos); err != nil {
			fmt.Fprintf(stderr, "Error merging reports: %v\n", err)
			return 1
		}
		return 0
	}

	// Read test results from stdin (go test -json output)
	testResults, err := parseTestJSON(stdin)
	if err != nil {
		fmt.Fprintf(stderr, "Error parsing test results: %v\n", err)
		return 1
	}

	// Read coverage data if provided
	var coverageData map[string]*CoverageInfo
	var coverageDetails *CoverageDetails
	if *coverageFile != "" {
		coverageData, coverageDetails, err = parseCoverageFileDetailed(*coverageFile, *sourceRoot)
		if err != nil {
			fmt.Fprintf(stderr, "Error parsing coverage file: %v\n", err)
			return 1
		}
	}

	// Generate report
	report := generate(testResults, coverageData, coverageDetails)

	// Detect performance regressions
	regressions := report.DetectPerformanceRegression(*slowThreshold)
	if len(regressions) > 0 {
		// Add to slowest tests list if there are regressions
		report.SlowestTests = append(report.SlowestTests, regressions...)
	}

	// Load previous report for comparison
	if *previousReport != "" {
		prev, err := loadReport(*previousReport)
		if err == nil {
			report.CompareTo(prev)
		}
	}

	// Compute derived fields before output
	report.computeDerivedFields()

	// Output report in requested format
	switch *outputFormat {
	case "json":
		output, err := json.MarshalIndent(report, "", "  ") // fails for a NaN or an infinite number
		if err != nil {
			fmt.Fprintf(stderr, "Error marshaling JSON: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, string(output))
	case "markdown":
		fmt.Fprint(stdout, report.RenderMarkdown())
	case "html":
		fmt.Fprint(stdout, report.RenderHTML())
	default:
		fmt.Fprintf(stderr, "Unknown format: %s\n", *outputFormat)
		return 1
	}
	return 0
}

// parseTestJSON reads go test -json output from reader
func parseTestJSON(r io.Reader) ([]TestResult, error) {
	decoder := json.NewDecoder(r)
	var results []TestResult
	tests := make(map[string]*TestResult) // key: "package::test"

	for {
		var event TestEvent
		err := decoder.Decode(&event)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode error: %w", err)
		}

		// Skip events with empty test names (package-level events)
		if event.Test == "" {
			continue
		}
		applyTestEvent(tests, event)
	}

	// Collect all tests with results
	for _, test := range tests {
		if test.Result != "" {
			results = append(results, *test)
		}
	}

	return results, nil
}

// applyTestEvent records a "run", "pass", "fail" or "skip" event of a test;
// the result of a test that was never started is ignored.
func applyTestEvent(tests map[string]*TestResult, event TestEvent) {
	key := event.Package + "::" + event.Test
	if event.Action == "run" {
		tests[key] = &TestResult{Package: event.Package, Test: event.Test}
		return
	}
	result := map[string]string{"pass": "PASS", "fail": "FAIL", "skip": "SKIP"}[event.Action]
	test, exists := tests[key]
	if result == "" || !exists {
		return
	}
	test.Result = result
	test.Elapsed = event.Elapsed
	if event.Action == "fail" {
		test.Output = event.Output
	}
}

// TestEvent represents a single line from go test -json output
type TestEvent struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Elapsed float64 `json:"Elapsed"`
	Output  string  `json:"Output"`
}

// TestResult represents a test execution result
type TestResult struct {
	Package string
	Test    string
	Result  string  // PASS, FAIL, SKIP
	Elapsed float64 // seconds
	Output  string  // error output
}

// CoverageInfo represents coverage for a package
type CoverageInfo struct {
	Package       string  `json:"package"`
	Coverage      float64 `json:"coverage"` // 0-100
	StmtCovered   int     `json:"stmt_covered"`
	StmtTotal     int     `json:"stmt_total"`
	IsLowCoverage bool    `json:"is_low_coverage"` // < 80%
}

func loadReport(path string) (*Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var report Report
	if err := json.Unmarshal(data, &report); err != nil {
		return nil, err
	}
	return &report, nil
}

// generate builds the report; tests replace it.
var generate = generateReport

func generateReport(tests []TestResult, coverage map[string]*CoverageInfo, details *CoverageDetails) *Report {
	stats := aggregateTests(tests)

	// Find slowest tests
	slowestTests := findSlowestTests(tests, 10)

	report := &Report{
		Timestamp:    formatTimestamp(),
		Tests:        stats,
		Coverage:     coverage,
		SlowestTests: slowestTests,
		Details:      details,
	}
	return report
}

// findSlowestTests returns the N slowest tests
func findSlowestTests(tests []TestResult, n int) []SlowTest {
	var slowTests []SlowTest
	for _, t := range tests {
		if t.Result == "PASS" || t.Result == "FAIL" { // Count passed and failed, skip skipped
			slowTests = append(slowTests, SlowTest{
				Package: t.Package,
				Test:    t.Test,
				Elapsed: t.Elapsed,
			})
		}
	}

	// Sort by elapsed time, descending
	sort.Slice(slowTests, func(i, j int) bool {
		return slowTests[i].Elapsed > slowTests[j].Elapsed
	})

	// Return top N
	if len(slowTests) > n {
		return slowTests[:n]
	}
	return slowTests
}

func aggregateTests(tests []TestResult) TestStats {
	stats := TestStats{
		ByPackage: make(map[string]*PackageStats),
		ByType:    make(map[string]*TypeStats),
	}

	for _, t := range tests {
		stats.Total++
		stats.TotalTime += t.Elapsed
		countResult(t.Result, &stats.Passed, &stats.Failed, &stats.Skipped)

		if stats.ByPackage[t.Package] == nil {
			stats.ByPackage[t.Package] = &PackageStats{}
		}
		pkg := stats.ByPackage[t.Package]
		pkg.Total++
		pkg.Package = t.Package
		pkg.TotalTime += t.Elapsed
		countResult(t.Result, &pkg.Passed, &pkg.Failed, &pkg.Skipped)

		testType := classifyTestType(t.Test)
		if stats.ByType[testType] == nil {
			stats.ByType[testType] = &TypeStats{Type: testType}
		}
		typ := stats.ByType[testType]
		typ.Total++
		countResult(t.Result, &typ.Passed, &typ.Failed, &typ.Skipped)
	}

	stats.PassRate = passRate(stats.Passed, stats.Total)
	for _, pkg := range stats.ByPackage {
		pkg.PassRate = passRate(pkg.Passed, pkg.Total)
	}
	for _, typ := range stats.ByType {
		typ.PassRate = passRate(typ.Passed, typ.Total)
	}

	return stats
}

// countResult adds one test result ("PASS", "FAIL" or "SKIP") to the matching counter.
func countResult(result string, passed, failed, skipped *int) {
	switch result {
	case "PASS":
		*passed++
	case "FAIL":
		*failed++
	case "SKIP":
		*skipped++
	}
}

// passRate is the percentage of passed tests, 0 if there are none.
func passRate(passed, total int) float64 {
	if total == 0 {
		return 0
	}
	return float64(passed) * 100 / float64(total)
}

func classifyTestType(testName string) string {
	if isRegressionTest(testName) {
		return "regression"
	}
	if isIntegrationTest(testName) {
		return "integration"
	}
	return "unit"
}

func isRegressionTest(name string) bool {
	// Tests with "Regression", "Regression" suffix, or from specific issues
	return contains(name, "Regression") ||
		contains(name, "Stale") ||
		contains(name, "Boundary") ||
		contains(name, "SearchOrder")
}

func isIntegrationTest(name string) bool {
	return contains(name, "Integration") || contains(name, "E2E")
}

func contains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

func formatTimestamp() string {
	// Simple timestamp format
	return "2006-01-02T15:04:05Z"
}
