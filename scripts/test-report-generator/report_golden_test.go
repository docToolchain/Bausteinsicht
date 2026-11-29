package main

import (
	"encoding/json"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/")

// golden compares got with testdata/<name>.golden (or rewrites it with -update).
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the golden file; run with -update if the change is intended\n--- got ---\n%s", name, got)
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

const testEvents = `{"Action":"run","Package":"p/a","Test":"TestOne"}
{"Action":"pass","Package":"p/a","Test":"TestOne","Elapsed":0.5}
{"Action":"run","Package":"p/a","Test":"TestStaleState"}
{"Action":"fail","Package":"p/a","Test":"TestStaleState","Elapsed":1.5,"Output":"boom"}
{"Action":"run","Package":"p/b","Test":"TestE2EFlow"}
{"Action":"skip","Package":"p/b","Test":"TestE2EFlow","Elapsed":0}
{"Action":"run","Package":"p/b","Test":"TestIntegrationDB"}
{"Action":"pass","Package":"p/b","Test":"TestIntegrationDB","Elapsed":3.25}
{"Action":"run","Package":"p/b","Test":"TestNeverFinished"}
{"Action":"pass","Package":"p/c","Test":"TestWithoutRun","Elapsed":9}
{"Action":"pass","Package":"p/a"}
{"Action":"output","Package":"p/a","Test":"TestOne","Output":"ignored"}
`

func fixtureTests(t *testing.T) []TestResult {
	t.Helper()
	results, err := parseTestJSON(strings.NewReader(testEvents))
	if err != nil {
		t.Fatal(err)
	}
	return results
}

func TestParseTestJSON(t *testing.T) {
	results := fixtureTests(t)
	byName := map[string]TestResult{}
	for _, r := range results {
		byName[r.Test] = r
	}
	if len(results) != 4 || len(byName) != 4 {
		t.Fatalf("want the 4 tests with a result, got %+v", results)
	}
	if r := byName["TestStaleState"]; r.Result != "FAIL" || r.Elapsed != 1.5 || r.Output != "boom" {
		t.Errorf("failed test: %+v", r)
	}
	if r := byName["TestE2EFlow"]; r.Result != "SKIP" {
		t.Errorf("skipped test: %+v", r)
	}
	if _, err := parseTestJSON(strings.NewReader("{not json")); err == nil {
		t.Error("invalid JSON must be an error")
	}
}

func TestAggregateTestsGolden(t *testing.T) {
	golden(t, "aggregate", asJSON(t, aggregateTests(fixtureTests(t))))
	golden(t, "aggregate_empty", asJSON(t, aggregateTests(nil)))
}

func TestParseCoverageFileDetailedGolden(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/m\n\ngo 1.25\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pkg", "a.go"), []byte("package pkg\n\nfunc A() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cov := `mode: set
example.com/m/pkg/a.go:3.10,3.12 1 1
example.com/m/pkg/a.go:5.1,6.2 2 0
example.com/m/pkg/b.go:1.1,2.2 3 4

broken line
example.com/m/pkg/c.go:1.1 1 1
example.com/m/pkg/c.go:1.1-2.2 1 1
example.com/m/pkg/c.go:1.1,2 1 1
other.org/x/d.go:1.1,2.2 4 0
`
	path := filepath.Join(dir, "coverage.out")
	if err := os.WriteFile(path, []byte(cov), 0o644); err != nil {
		t.Fatal(err)
	}
	pkgs, details, err := parseCoverageFileDetailed(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	// The temporary directory differs per run.
	for _, fc := range details.Files {
		fc.LocalPath = strings.ReplaceAll(filepath.ToSlash(fc.LocalPath), filepath.ToSlash(dir), "<root>")
	}
	golden(t, "coverage_pkgs", asJSON(t, pkgs))
	golden(t, "coverage_details", asJSON(t, details))

	if _, _, err := parseCoverageFileDetailed(filepath.Join(dir, "missing.out"), dir); err == nil {
		t.Error("a missing file must be an error")
	}
	empty := filepath.Join(dir, "empty.out")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if p, d, err := parseCoverageFileDetailed(empty, dir); err != nil || len(p) != 0 || len(d.Files) != 0 {
		t.Errorf("empty coverage file: %v %v %v", p, d, err)
	}
}

// fixtureReport is a report with every optional section filled.
func fixtureReport(t *testing.T) *Report {
	t.Helper()
	tests := fixtureTests(t)
	cov := map[string]*CoverageInfo{
		"example.com/m/pkg":  {Package: "example.com/m/pkg", Coverage: 40, StmtCovered: 4, StmtTotal: 10, IsLowCoverage: true},
		"example.com/m/good": {Package: "example.com/m/good", Coverage: 95, StmtCovered: 19, StmtTotal: 20},
	}
	details := &CoverageDetails{
		ModuleName: "example.com/m",
		Files: map[string]*FileCoverage{
			"example.com/m/pkg/a.go": {
				ImportPath: "example.com/m/pkg/a.go", StmtTotal: 3, StmtCovered: 1, Coverage: 33.3,
				Blocks:      []CoverageBlock{{StartLine: 1, EndLine: 2, NumStmt: 1, Count: 1}, {StartLine: 3, EndLine: 4, NumStmt: 2, Count: 0}},
				SourceLines: []string{"", "package pkg", "// <b>", "func A() {}", "}"},
			},
			"example.com/m/good/g.go": {
				ImportPath: "example.com/m/good/g.go", Coverage: 90,
				Blocks: []CoverageBlock{{StartLine: 1, EndLine: 1, NumStmt: 1, Count: 2}}, SourceLines: []string{"", "package good"},
			},
			"example.com/m/mid/m.go": {
				ImportPath: "example.com/m/mid/m.go", Coverage: 60,
				Blocks: []CoverageBlock{{StartLine: 1, EndLine: 1, NumStmt: 1, Count: 0}}, SourceLines: []string{"", "package mid"},
			},
			"example.com/m/pkg/a_test.go": {ImportPath: "example.com/m/pkg/a_test.go", SourceLines: []string{"", "x"}},
			"example.com/m/nosrc.go":      {ImportPath: "example.com/m/nosrc.go"},
		},
	}
	r := generateReport(tests, cov, details)
	prev := &Report{
		Tests:    TestStats{Total: 4, Passed: 4, PassRate: 100, TotalTime: 20, Failed: 0},
		Coverage: map[string]*CoverageInfo{"p": {StmtTotal: 10, StmtCovered: 9}},
	}
	r.CompareTo(prev)
	r.SlowestTests = append(r.SlowestTests, r.DetectPerformanceRegression(0.5)...)
	r.computeDerivedFields()
	return r
}

func TestReportRendersGolden(t *testing.T) {
	r := fixtureReport(t)
	golden(t, "report_json", asJSON(t, r))
	golden(t, "report_tomarkdown", r.ToMarkdown())
	golden(t, "report_rendermarkdown", r.RenderMarkdown())
	golden(t, "report_tohtml", r.ToHTML())
	golden(t, "report_renderhtml", r.RenderHTML())
	golden(t, "report_linelevel", r.renderLineLevelCoverage())

	bare := &Report{Tests: TestStats{ByPackage: map[string]*PackageStats{}, ByType: map[string]*TypeStats{}}}
	golden(t, "report_bare_rendermarkdown", bare.RenderMarkdown())
	golden(t, "report_bare_tomarkdown", bare.ToMarkdown())
	golden(t, "report_bare_linelevel", bare.renderLineLevelCoverage())

	worse := fixtureReport(t)
	worse.Delta = &ReportDelta{PassRateChange: -3.5, CoverageChange: -1, PerformanceChange: -12, NewFailures: 2, ResolvedFailures: 1}
	golden(t, "report_worse_rendermarkdown", worse.RenderMarkdown())
	golden(t, "report_worse_tomarkdown", worse.ToMarkdown())
}

func osReports(t *testing.T) []OSReport {
	t.Helper()
	linux := fixtureReport(t)
	windows := fixtureReport(t)
	windows.Tests.ByPackage["p/a"].Total++
	windows.Tests.Failed = 1
	delete(windows.Tests.ByPackage, "p/b")
	macos := fixtureReport(t)
	macos.Tests.ByPackage["p/new"] = &PackageStats{Package: "p/new", Total: 1, Passed: 1, PassRate: 100}
	return []OSReport{
		{OS: "linux", Icon: "L", Label: "Linux", Report: linux},
		{OS: "windows", Icon: "W", Label: "Windows", Report: windows},
		{OS: "macos", Icon: "M", Label: "macOS", Report: macos},
	}
}

func TestMergedReportGolden(t *testing.T) {
	reports := osReports(t)
	golden(t, "merge_overview", renderOverviewTab(reports))
	golden(t, "merge_html", renderMergedHTML(reports))
	golden(t, "merge_overview_single", renderOverviewTab(reports[:1]))
	diffs := getPackageDifferences(reports)
	golden(t, "merge_differences", strings.Join(sortedPackages(diffs), "\n")+"\n")
	// One report differs from itself only where tests failed.
	if got := getPackageDifferences(reports[:1]); len(got) != 1 || got["p/a"] == nil {
		t.Errorf("only the package with a failure is listed: %v", got)
	}
	if renderMergedHTML(nil) != "" {
		t.Error("no reports, no HTML")
	}
}

func TestRunMerge(t *testing.T) {
	dir := t.TempDir()
	r := fixtureReport(t)
	data, _ := json.Marshal(r)
	paths := map[string]string{}
	for _, n := range []string{"linux", "windows", "macos"} {
		p := filepath.Join(dir, n+".json")
		if err := os.WriteFile(p, data, 0o644); err != nil {
			t.Fatal(err)
		}
		paths[n] = p
	}
	if err := runMerge(io.Discard, paths["linux"], paths["windows"], paths["macos"]); err != nil {
		t.Errorf("merge of three reports: %v", err)
	}
	if err := runMerge(io.Discard, "", "", ""); err == nil {
		t.Error("no reports must be an error")
	}
	for _, args := range [][3]string{{"x", "", ""}, {"", "x", ""}, {"", "", "x"}} {
		if err := runMerge(io.Discard, args[0], args[1], args[2]); err == nil {
			t.Errorf("missing report %v must be an error", args)
		}
	}
}

func fixtureTrends() []TrendData {
	return []TrendData{
		{Timestamp: "2026-03", PassRate: 99, Coverage: 80, AvgTestTime: 0.1, FailureCount: 1, TotalTests: 100},
		{Timestamp: "2026-01", PassRate: 90, Coverage: 70, AvgTestTime: 0.1, FailureCount: 10, TotalTests: 100},
		{Timestamp: "2026-02", PassRate: 95, Coverage: 60, AvgTestTime: 0.3, FailureCount: 5, TotalTests: 100},
		{Timestamp: "2026-04", PassRate: 99, Coverage: 80, AvgTestTime: 0.05, FailureCount: 1, TotalTests: 100},
	}
}

func TestTrendsGolden(t *testing.T) {
	golden(t, "trend_markdown", GenerateTrendMarkdown(fixtureTrends()))
	golden(t, "trend_markdown_single", GenerateTrendMarkdown(fixtureTrends()[:1]))
	if GenerateTrendMarkdown(nil) != "" {
		t.Error("no trends, no Markdown")
	}
	golden(t, "trend_breakpoints", asJSON(t, FindTrendBreakpoints(fixtureTrends(), 4)))
	golden(t, "trend_breakpoints_none", asJSON(t, FindTrendBreakpoints(fixtureTrends(), 1000)))
	if got := FindTrendBreakpoints(fixtureTrends()[:1], 1); len(got) != 0 {
		t.Errorf("one trend has no breakpoints: %v", got)
	}
}
