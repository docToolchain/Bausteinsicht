package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMainExitsWithTheCodeOfRun(t *testing.T) {
	oldExit, oldArgs := exit, os.Args
	t.Cleanup(func() { exit, os.Args = oldExit, oldArgs })
	code := -1
	exit = func(c int) { code = c }
	os.Args = []string{"test-report-generator", "-nonsense-flag"}
	main()
	if code == 0 || code == -1 {
		t.Errorf("exit code %d", code)
	}
}

func TestCoverageFileWithALineThatIsTooLongAndOneWithTwoColons(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coverage.out")
	if err := os.WriteFile(path, []byte("mode: set\n"+strings.Repeat("x", 2<<20)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := parseCoverageFile(path); err == nil || !strings.Contains(err.Error(), "scan coverage file") {
		t.Errorf("a line over the buffer limit: %v", err)
	}
	if _, ok := parseCoverageBlockLine("a:b:c 1 1"); ok {
		t.Error("a location with two colons is no block line")
	}
}

func TestDeltaOfEveryDirection(t *testing.T) {
	worse := &Report{Delta: &ReportDelta{PassRateChange: -2, CoverageChange: -1, PerformanceChange: -5}}
	better := &Report{Delta: &ReportDelta{PassRateChange: 3, CoverageChange: 2, PerformanceChange: 4, NewFailures: 1}}
	for name, r := range map[string]*Report{"worse": worse, "better": better} {
		md := r.RenderMarkdown()
		html := r.RenderHTML()
		if !strings.Contains(md, "Pass Rate") || !strings.Contains(html, "Pass Rate") {
			t.Errorf("%s: the pass rate change is shown", name)
		}
	}
	if !strings.Contains(better.RenderMarkdown(), "slower") || !strings.Contains(worse.RenderMarkdown(), "faster") {
		t.Error("performance direction")
	}
	if !strings.Contains(better.deltaMarkdown(), "slower") {
		t.Error("deltaMarkdown of a slower run")
	}
	var b strings.Builder
	writeChange(&b, 2, "up %v", "down %v", 0)
	writeChange(&b, -2, "up %v", "down %v", 2)
	if b.String() != "up 2down 2" {
		t.Errorf("%q", b.String())
	}
}

func TestPassRateTrendIconWorse(t *testing.T) {
	trends := []TrendData{{Timestamp: "1", PassRate: 100}, {Timestamp: "2", PassRate: 90}}
	if got := passRateTrendIcon(trends, trends[1]); got != "📉" {
		t.Errorf("%q", got)
	}
}

func TestRunJSONReportThatCannotBeWritten(t *testing.T) {
	// A NaN is no JSON number; the report carries a pass rate.
	old := generate
	generate = func([]TestResult, map[string]*CoverageInfo, *CoverageDetails) *Report {
		r := &Report{}
		r.Tests.PassRate = math.NaN()
		return r
	}
	t.Cleanup(func() { generate = old })
	var out, errOut bytes.Buffer
	if code := run([]string{"-format", "json"}, strings.NewReader(""), &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "marshaling JSON") {
		t.Errorf("code %d, err %q", code, errOut.String())
	}
}
