package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunJSONMarkdownHTMLAndErrors(t *testing.T) {
	dir := t.TempDir()
	cov := filepath.Join(dir, "coverage.out")
	if err := os.WriteFile(cov, []byte("mode: set\nexample.com/m/a.go:1.1,2.2 2 1\nexample.com/m/a.go:3.1,4.2 2 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := filepath.Join(dir, "previous.json")
	prevReport, _ := json.Marshal(&Report{Tests: TestStats{Total: 2, Passed: 2, PassRate: 100, TotalTime: 1}})
	if err := os.WriteFile(prev, prevReport, 0o644); err != nil {
		t.Fatal(err)
	}

	runWith := func(stdin string, args ...string) (int, string, string) {
		var out, errOut bytes.Buffer
		code := run(args, strings.NewReader(stdin), &out, &errOut)
		return code, out.String(), errOut.String()
	}

	code, out, _ := runWith(testEvents, "-coverage", cov, "-source-root", dir, "-previous", prev, "-slow-threshold", "0.1")
	var report Report
	if code != 0 || json.Unmarshal([]byte(out), &report) != nil || report.Tests.Total != 4 || report.Delta == nil || len(report.LowCoverageList) != 1 {
		t.Errorf("json report: code %d\n%s", code, out)
	}
	if code, out, _ := runWith(testEvents, "-format", "markdown"); code != 0 || !strings.Contains(out, "## 📊 Test Report") {
		t.Errorf("markdown: code %d\n%s", code, out)
	}
	if code, out, _ := runWith(testEvents, "-format", "html"); code != 0 || !strings.Contains(out, "<!DOCTYPE html>") {
		t.Errorf("html: code %d", code)
	}

	if code, _, errOut := runWith(testEvents, "-format", "pdf"); code != 1 || !strings.Contains(errOut, "Unknown format: pdf") {
		t.Errorf("unknown format: code %d %q", code, errOut)
	}
	if code, _, errOut := runWith("{broken", "-format", "json"); code != 1 || !strings.Contains(errOut, "Error parsing test results") {
		t.Errorf("broken input: code %d %q", code, errOut)
	}
	if code, _, errOut := runWith(testEvents, "-coverage", filepath.Join(dir, "missing.out")); code != 1 || !strings.Contains(errOut, "Error parsing coverage file") {
		t.Errorf("missing coverage: code %d %q", code, errOut)
	}
	// A previous report that cannot be read is ignored.
	if code, _, _ := runWith(testEvents, "-previous", filepath.Join(dir, "missing.json")); code != 0 {
		t.Errorf("a missing previous report is not an error: code %d", code)
	}
	if code, _, _ := runWith("", "-nonsense"); code != 2 {
		t.Errorf("an unknown flag exits with 2: %d", code)
	}
	if code, _, _ := runWith("", "-h"); code != 0 {
		t.Errorf("-h exits with 0: %d", code)
	}

	// Merge mode.
	rep := filepath.Join(dir, "linux.json")
	if err := os.WriteFile(rep, []byte(out), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := runWith("", "-merge", "-report-linux", rep); code != 0 || !strings.Contains(out, "Multi-OS Test Report Dashboard") {
		t.Errorf("merge: code %d", code)
	}
	if code, _, errOut := runWith("", "-merge"); code != 1 || !strings.Contains(errOut, "Error merging reports") {
		t.Errorf("merge without reports: code %d %q", code, errOut)
	}
}

func TestLoadReports(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.json")
	if err := os.WriteFile(good, []byte(`{"tests":{"total":3}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, load := range []func(string) (*Report, error){loadReport, loadReportFromJSON} {
		if r, err := load(good); err != nil || r.Tests.Total != 3 {
			t.Errorf("good report: %v %v", r, err)
		}
		if _, err := load(bad); err == nil {
			t.Error("invalid JSON must be an error")
		}
		if _, err := load(filepath.Join(dir, "missing.json")); err == nil {
			t.Error("a missing file must be an error")
		}
	}
}

func TestParseCoverageFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "coverage.out")
	data := "mode: set\nexample.com/m/a/a.go:1.1,2.2 4 1\nexample.com/m/a/a.go:3.1,4.2 6 0\n\nshort line\nexample.com/m/b/b.go:1.1,2.2 x 1\nexample.com/m/b/b.go:1.1,2.2 1 y\nexample.com/m/b/b.go:5.1,6.2 2 3\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := parseCoverageFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a, b := got["example.com/m/a"], got["example.com/m/b"]
	if a == nil || a.StmtTotal != 10 || a.StmtCovered != 4 || a.Coverage != 40 || !a.IsLowCoverage {
		t.Errorf("package a: %+v", a)
	}
	if b == nil || b.StmtTotal != 2 || b.IsLowCoverage {
		t.Errorf("package b (the lines with a bad number are skipped): %+v", b)
	}
	if _, err := parseCoverageFile(filepath.Join(dir, "missing.out")); err == nil {
		t.Error("a missing file must be an error")
	}
	empty := filepath.Join(dir, "empty.out")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := parseCoverageFile(empty); err != nil || len(got) != 0 {
		t.Errorf("empty file: %v %v", got, err)
	}
}

func TestModuleNameAndPaths(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// A go.mod without a module line does not stop the search for the parent's.
	if err := os.WriteFile(filepath.Join(sub, "go.mod"), []byte("go 1.25\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("// c\nmodule example.com/m\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if name, err := readModuleName(sub); err != nil || name != "example.com/m" {
		t.Errorf("module name: %q %v", name, err)
	}
	if _, err := readModuleName(filepath.Join(t.TempDir(), "x")); err == nil {
		t.Log("a go.mod above the temporary directory of this machine: the not-found path is not checked")
	}

	if got := resolveModulePath("example.com/m/p/f.go", root, ""); got != "" {
		t.Errorf("no module name: %q", got)
	}
	if got := resolveModulePath("other.org/x/f.go", root, "example.com/m"); got != "" {
		t.Errorf("a file of another module: %q", got)
	}
	if got := resolveModulePath("example.com/m/p/f.go", root, "example.com/m"); got != filepath.Join(root, "p", "f.go") {
		t.Errorf("a file of the module: %q", got)
	}
	if got := extractPackage("file.go"); got != "file.go" {
		t.Errorf("a path without a slash: %q", got)
	}
}

func TestTrendHelpers(t *testing.T) {
	r := &Report{
		Timestamp: "2026-01-01",
		Tests:     TestStats{Total: 4, Failed: 1, PassRate: 75, TotalTime: 8},
		Coverage:  map[string]*CoverageInfo{"p": {StmtTotal: 10, StmtCovered: 5}},
	}
	trend := r.ExtractTrend()
	if trend.AvgTestTime != 2 || trend.Coverage != 50 || trend.FailureCount != 1 || trend.RegressionPct != 0 {
		t.Errorf("trend: %+v", trend)
	}
	r.RegressionTests = &RegressionTestStats{Total: 2, PassRate: 50}
	if got := r.ExtractTrend().RegressionPct; got != 50 {
		t.Errorf("regression pass rate: %v", got)
	}
	if got := (&Report{}).ExtractTrend(); got.AvgTestTime != 0 {
		t.Errorf("an empty report has no average: %+v", got)
	}

	trends := []TrendData{{Timestamp: "a", PassRate: 90, Coverage: 70}, {Timestamp: "b", PassRate: 95, Coverage: 75}}
	html := r.RenderAdvancedHTML(trends)
	for _, want := range []string{"Historical Trends", "'a', 'b'", "90.0, 95.0", "70.0, 75.0", "</body>"} {
		if !strings.Contains(html, want) {
			t.Errorf("the advanced HTML lacks %q", want)
		}
	}
	if got := formatTrendMetric(trends, "Unknown"); got != "0.0, 0.0" {
		t.Errorf("an unknown metric: %q", got)
	}
	if joinStrings(nil, ",") != "" || joinStrings([]string{"x"}, ",") != "x" || joinStrings([]string{"x", "y"}, "-") != "x-y" {
		t.Error("joinStrings")
	}

	// Equal pass rates keep the arrow.
	same := []TrendData{{Timestamp: "a", PassRate: 90}, {Timestamp: "b", PassRate: 90}}
	if got := GenerateTrendMarkdown(same); strings.Count(got, "→") != 2 {
		t.Errorf("equal pass rates:\n%s", got)
	}
}

func TestReportSmallPaths(t *testing.T) {
	// DetectPerformanceRegression
	if got := (&Report{}).DetectPerformanceRegression(2); len(got) != 0 {
		t.Errorf("no tests, no regressions: %v", got)
	}
	r := &Report{Tests: TestStats{Total: 4, TotalTime: 4}, SlowestTests: []SlowTest{{Test: "slow", Elapsed: 5}, {Test: "ok", Elapsed: 1}}}
	if got := r.DetectPerformanceRegression(2); len(got) != 1 || got[0].Test != "slow" {
		t.Errorf("regressions: %v", got)
	}

	// CompareTo: nothing, no totals, resolved failures.
	r.CompareTo(nil)
	if r.Delta != nil {
		t.Error("no previous report, no delta")
	}
	cur := &Report{Tests: TestStats{Total: 0, Failed: 1}}
	cur.CompareTo(&Report{Tests: TestStats{Total: 0, Failed: 3}})
	if cur.Delta.PassRateChange != 0 || cur.Delta.PerformanceChange != 0 || cur.Delta.NewFailures != 0 || cur.Delta.ResolvedFailures != 2 {
		t.Errorf("delta: %+v", cur.Delta)
	}
	cur.CompareTo(&Report{Tests: TestStats{Total: 1, Failed: 0}})
	if cur.Delta.NewFailures != 1 {
		t.Errorf("new failures: %+v", cur.Delta)
	}

	// calculateOverallCoverage
	if calculateOverallCoverage(nil) != 0 || calculateOverallCoverage(map[string]*CoverageInfo{"p": {}}) != 0 {
		t.Error("no statements, no coverage")
	}

	// Skipped tests are not slow tests, and only n are kept.
	tests := []TestResult{{Test: "a", Result: "PASS", Elapsed: 1}, {Test: "b", Result: "SKIP", Elapsed: 9}, {Test: "c", Result: "FAIL", Elapsed: 3}, {Test: "d", Result: "PASS", Elapsed: 2}}
	if got := findSlowestTests(tests, 2); len(got) != 2 || got[0].Test != "c" || got[1].Test != "d" {
		t.Errorf("slowest: %v", got)
	}

	// The change lines of the Markdown report leave out what did not change.
	var b strings.Builder
	writeChange(&b, 0, "%v", "%v", 0)
	if b.Len() != 0 {
		t.Errorf("no change, no line: %q", b.String())
	}

	// Only the slowest 5 (ToMarkdown) or 10 (RenderMarkdown) are listed.
	many := &Report{Tests: TestStats{ByPackage: map[string]*PackageStats{}, ByType: map[string]*TypeStats{}}}
	for i := 0; i < 12; i++ {
		many.SlowestTests = append(many.SlowestTests, SlowTest{Package: "p", Test: "t" + string(rune('a'+i)), Elapsed: float64(i)})
	}
	if got := many.ToMarkdown(); strings.Contains(got, "6. ") || !strings.Contains(got, "5. ") {
		t.Errorf("ToMarkdown lists the top 5:\n%s", got)
	}
	if got := many.RenderMarkdown(); strings.Contains(got, "11. ") || !strings.Contains(got, "10. ") {
		t.Errorf("RenderMarkdown lists the top 10:\n%s", got)
	}
}
