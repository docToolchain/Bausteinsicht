package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunWritesTheReport(t *testing.T) {
	plan := filepath.Join(t.TempDir(), "plan.adoc")
	if err := os.WriteFile(plan, []byte("== 1. Basic (1 tests)\n\n| 1.1 | Init | Run | Ok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	in := strings.NewReader(`{"Action":"pass","Package":"p","Test":"TestX/1.1_Init"}` + "\n")
	if code := run([]string{"-plan", plan}, in, &out, &errOut); code != 0 || !strings.Contains(out.String(), "1.1") {
		t.Errorf("code %d, out %q, err %q", code, out.String(), errOut.String())
	}
}

func TestRunReportsWhatWentWrong(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"-plan", filepath.Join(t.TempDir(), "missing.adoc")}, strings.NewReader(""), &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "parsing plan") {
		t.Errorf("a missing plan: %d %q", code, errOut.String())
	}
	plan := filepath.Join(t.TempDir(), "plan.adoc")
	if err := os.WriteFile(plan, []byte("== 1. Basic (1 tests)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	errOut.Reset()
	if code := run([]string{"-plan", plan}, strings.NewReader("not json"), &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "parsing go test -json") {
		t.Errorf("a stream that is not JSON: %d %q", code, errOut.String())
	}
	errOut.Reset()
	if code := run([]string{"-nonsense"}, strings.NewReader(""), &out, &errOut); code != 2 {
		t.Errorf("an unknown flag: %d", code)
	}
}

func TestParsePlanWithALineThatIsTooLong(t *testing.T) {
	plan := filepath.Join(t.TempDir(), "plan.adoc")
	if err := os.WriteFile(plan, []byte(strings.Repeat("x", 2<<20)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := parsePlan(plan); err == nil {
		t.Error("a line over the buffer limit is an error")
	}
}

func TestMainExitsWithTheCodeOfRun(t *testing.T) {
	oldExit, oldArgs := exit, os.Args
	t.Cleanup(func() { exit, os.Args = oldExit, oldArgs })
	code := -1
	exit = func(c int) { code = c }
	os.Args = []string{"e2e-test-report-gen", "-plan", filepath.Join(t.TempDir(), "missing.adoc")}
	main()
	if code != 1 {
		t.Errorf("exit code %d", code)
	}
}

func TestStatusesOfEveryKindInTheSummary(t *testing.T) {
	lines := []planLine{
		{id: "99.1", description: "passes", section: "99. Tail"},
		{id: "99.2", description: "fails", section: "99. Tail"},
		{id: "99.3", description: "skipped at run time", section: "99. Tail"},
		{id: "99.4", description: "never automated", section: "99. Tail"},
		{id: "99.5", description: "mapped test did not run", section: "99. Tail"},
	}
	results, err := parseTestJSON(strings.NewReader(strings.Join([]string{
		`{"Action":"pass","Test":"TestA/99.1_ok"}`,
		`{"Action":"fail","Test":"TestA/99.2_bad"}`,
		`{"Action":"skip","Test":"TestA/99.3_skipped"}`,
		"",
	}, "\n")))
	if err != nil {
		t.Fatal(err)
	}
	auto := detectPlanIDs(results)
	auto["99.5"] = []string{"TestA/99.5_missing"}
	report := buildReport(lines, results, auto)
	if !strings.Contains(report, "| 99. Tail | 5 | 1 | 1 | 1 | 1 | 1") {
		t.Errorf("one line of each status:\n%s", report)
	}
	if n, letter, line := splitPlanID("not-an-id"); n != 0 || letter != "not-an-id" || line != 0 {
		t.Errorf("an ID that is no plan ID: %d %q %d", n, letter, line)
	}
}
