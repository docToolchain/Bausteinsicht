package stale

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestDetectEdgeCases(t *testing.T) {
	if res, err := Detect(nil, "m.jsonc", DefaultConfig()); err != nil || len(res.StaleElements) != 0 {
		t.Errorf("no model: %+v %v", res, err)
	}

	old := time.Now().AddDate(-2, 0, 0).Format(time.RFC3339)
	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"stale":    {Kind: "system", Title: "Stale", LastModified: old},
			"archived": {Kind: "system", Title: "Archived", LastModified: old, Status: model.StatusArchived},
			"kind":     {Kind: "external", Title: "Excluded kind", LastModified: old},
			"tagged":   {Kind: "system", Title: "Excluded tag", LastModified: old, Tags: []string{"keep"}},
			"status":   {Kind: "system", Title: "Has a status", LastModified: old, Status: model.StatusDeprecated},
			"adr":      {Kind: "system", Title: "Has an ADR", LastModified: old, Decisions: []string{"ADR-1"}},
		},
		Relationships: []model.Relationship{
			{From: "stale", To: "adr"},
			{From: "ghost", To: "adr"}, // an end that is not in the model
			{From: "stale", To: "ghost"},
		},
	}
	cfg := StaleConfig{ThresholdDays: 30, ExcludeKinds: []string{"external"}, ExcludeTags: []string{"keep"}}
	// The model file does not exist: no date from git, the dates of the elements count.
	res, err := Detect(m, filepath.Join(t.TempDir(), "missing.jsonc"), cfg)
	if err != nil || len(res.StaleElements) != 1 || res.StaleElements[0].ID != "stale" {
		t.Fatalf("only the stale element is flagged: %+v %v", res.StaleElements, err)
	}
	if res.StaleElements[0].OutgoingRelCount != 1 {
		t.Errorf("relationships to elements that are not there are not counted: %+v", res.StaleElements[0])
	}
	if res.TotalElements != 6 {
		t.Errorf("total: %d", res.TotalElements)
	}

	deep := model.Element{Kind: "system"}
	for i := 0; i <= model.MaxElementDepth; i++ {
		deep = model.Element{Kind: "system", Children: map[string]model.Element{"c": deep}}
	}
	if _, err := Detect(&model.BausteinsichtModel{Model: map[string]model.Element{"root": deep}}, "m.jsonc", cfg); err == nil || !strings.Contains(err.Error(), "flattening") {
		t.Errorf("a model that is too deep: %v", err)
	}
}

func TestRiskOrderAndFormatting(t *testing.T) {
	if riskOrder(RiskHigh) != 3 || riskOrder(RiskMedium) != 2 || riskOrder(RiskLow) != 1 || riskOrder("other") != 0 {
		t.Error("riskOrder")
	}
	res := DetectionResult{StaleElements: []StaleElement{{ID: "v", Title: "In a view", Kind: "system", IsViewIncluded: true, Risk: RiskMedium}}, TotalElements: 3}
	if got := FormatText(res); !strings.Contains(got, "Included in a view") {
		t.Errorf("an element that is in a view:\n%s", got)
	}
	if got, err := FormatJSON(res); err != nil || !strings.Contains(got, `"staleElements"`) {
		t.Errorf("JSON: %v", err)
	}
}

func TestStyleHelpers(t *testing.T) {
	if got := removeStyleProperties("dashed;fillColor=red;rounded=1;", []string{"fillColor"}); got != "dashed;rounded=1;" {
		t.Errorf("a flag stays, the key goes: %q", got)
	}
	if got := removeStyleProperties("fillColor=red;", []string{"fillColor"}); got != "" {
		t.Errorf("nothing left: %q", got)
	}
	if got := setStyleProperty("dashed;fillColor=red;", "fillColor", "blue"); got != "dashed;fillColor=blue;" {
		t.Errorf("update: %q", got)
	}
	if got := setStyleProperty("", "a", "b"); got != "a=b;" {
		t.Errorf("insert: %q", got)
	}
}

func writeDrawio(t *testing.T, dir string, readOnly bool) string {
	t.Helper()
	doc := drawio.NewDocument()
	page := doc.AddPage("view-v", "V")
	if err := page.CreateElement(drawio.ElementData{ID: "a", Kind: "system", Title: "A", Width: 10, Height: 10}, "fillColor=#ffffff;"); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "d.drawio")
	if err := drawio.SaveDocument(path, doc); err != nil {
		t.Fatal(err)
	}
	if readOnly {
		if err := os.Chmod(path, 0o444); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestMarkAndUnmarkErrors(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing.drawio")
	if err := MarkInDrawio(nil, missing); err == nil || !strings.Contains(err.Error(), "loading draw.io document") {
		t.Errorf("a missing diagram: %v", err)
	}
	if _, err := UnmarkInDrawio(missing); err == nil || !strings.Contains(err.Error(), "loading draw.io document") {
		t.Errorf("a missing diagram: %v", err)
	}

	// A diagram that is read-only is not replaced.
	if runtime.GOOS != "windows" && os.Geteuid() != 0 {
		path := writeDrawio(t, t.TempDir(), true)
		if err := MarkInDrawio([]StaleElement{{ID: "a", Risk: RiskHigh}}, path); err == nil || !strings.Contains(err.Error(), "saving draw.io document") {
			t.Errorf("a read-only diagram: %v", err)
		}
		if _, err := UnmarkInDrawio(path); err == nil || !strings.Contains(err.Error(), "saving draw.io document") {
			t.Errorf("a read-only diagram: %v", err)
		}
	}

	// A page without a root is skipped when marking.
	doc := drawio.NewDocument()
	page := doc.AddPage("view-x", "X")
	page.Root().Parent().RemoveChild(page.Root())
	markPageStaleElements(page, []StaleElement{{ID: "a"}})
}

func TestGetLastModifiedDateEdgeCases(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "m.jsonc")
	if err := os.WriteFile(file, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := GetLastModifiedDate(filepath.Join(dir, "missing")); err == nil || !strings.Contains(err.Error(), "file not found") {
		t.Errorf("a file that is not there: %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	// Without git: no date and no error.
	t.Setenv("PATH", t.TempDir())
	if got, err := GetLastModifiedDate(file); err != nil || !got.IsZero() {
		t.Errorf("no git: %v %v", got, err)
	}
	// A git that prints nothing (a file that is not tracked), and one that prints no date.
	for script, wantErr := range map[string]bool{`exit 0`: false, `echo "not a date"`: true, `exit 1`: false} {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin)
		got, err := GetLastModifiedDate(file)
		if (err != nil) != wantErr || (err == nil && !got.IsZero()) {
			t.Errorf("git %q: %v %v", script, got, err)
		}
	}
}

func TestDaysSinceAndIsStaleOfAZeroTime(t *testing.T) {
	if DaysSince(time.Time{}) != 0 || IsStale(time.Time{}, 30) {
		t.Error("an unknown date is neither old nor stale")
	}
}

func TestGetLastModifiedDateWithoutAWorkingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a working directory cannot be removed on Windows")
	}
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "gone")
	if err := os.Mkdir(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(gone); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()
	if err := os.Remove(gone); err != nil {
		t.Skip("the working directory cannot be removed here")
	}
	if _, err := os.Getwd(); err == nil {
		t.Skip("this system still knows the path of a removed working directory (macOS)")
	}
	if _, err := GetLastModifiedDate("relative.jsonc"); err == nil || !strings.Contains(err.Error(), "resolving path") {
		t.Errorf("a relative path without a working directory: %v", err)
	}
}

func TestFormatJSONWithATimeThatJSONCannotWrite(t *testing.T) {
	date, err := time.Parse(time.RFC3339, "2026-01-01T00:00:00+24:00")
	if err != nil {
		t.Skip("this Go version rejects the offset already:", err)
	}
	if out, err := FormatJSON(DetectionResult{Timestamp: date}); err == nil || out != "" {
		t.Errorf("an error, not empty output with success: %q %v", out, err)
	}
}
