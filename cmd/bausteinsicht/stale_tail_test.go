package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/stale"
)

func TestStaleRejectsANegativeThreshold(t *testing.T) {
	negative := strings.Replace(staleTestModel, `"specification"`, `"meta": {"staleDetection": {"thresholdDays": -5}}, "specification"`, 1)
	neg := filepath.Join(t.TempDir(), "architecture.jsonc")
	if err := os.WriteFile(neg, []byte(negative), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "stale", "--model", neg); err == nil || !strings.Contains(err.Error(), "non-negative") {
		t.Errorf("a negative threshold in the model: %v", err)
	}
}

func TestStaleDrawioMarkingAndItsFailures(t *testing.T) {
	path := writeStaleTestModel(t)
	dir := filepath.Dir(path)
	drawio := filepath.Join(dir, "architecture.drawio")
	elements := []stale.StaleElement{{ID: "user"}}
	var stderr bytes.Buffer

	// No diagram next to the model: marking and unmarking silently do nothing.
	if err := applyDrawioMarking(elements, path, "", &stderr); err != nil {
		t.Errorf("mark without a diagram: %v", err)
	}
	if err := applyDrawioUnmarking(path, "", &stderr); err != nil {
		t.Errorf("unmark without a diagram: %v", err)
	}
	// An explicit diagram that is not there is an error, a detected one that vanished is not.
	if err := applyDrawioMarking(elements, path, "does-not-exist.drawio", &stderr); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("mark, explicit and missing: %v", err)
	}
	if err := applyDrawioUnmarking(path, "does-not-exist.drawio", &stderr); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("unmark, explicit and missing: %v", err)
	}
	if err := applyDrawioUnmarking(path, "../outside.drawio", &stderr); err == nil || !strings.Contains(err.Error(), "drawio-file path") {
		t.Errorf("unmark outside of the working directory: %v", err)
	}
	if err := applyDrawioMarking(elements, path, "../outside.drawio", &stderr); err == nil || !strings.Contains(err.Error(), "drawio-file path") {
		t.Errorf("mark outside of the working directory: %v", err)
	}
	// A diagram that cannot be read is reported.
	if err := os.WriteFile(drawio, []byte("not xml"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := applyDrawioMarking(elements, path, "", &stderr); err == nil || !strings.Contains(stderr.String(), "Failed to mark") {
		t.Errorf("mark a broken diagram: %v", err)
	}
	if err := applyDrawioUnmarking(path, "", &stderr); err == nil || !strings.Contains(stderr.String(), "Failed to unmark") {
		t.Errorf("unmark a broken diagram: %v", err)
	}
	// A good diagram is marked and unmarked again.
	good := `<mxfile><diagram id="d" name="d"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>` +
		`<object bausteinsicht_id="user" id="v--user"><mxCell style="fillColor=#ffffff;" vertex="1" parent="1"/></object>` +
		`</root></mxGraphModel></diagram></mxfile>`
	if err := os.WriteFile(drawio, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if err := applyDrawioMarking(elements, path, "", &stderr); err != nil || !strings.Contains(stderr.String(), "Marked 1 stale") {
		t.Errorf("mark: %v %q", err, stderr.String())
	}
	if err := applyDrawioUnmarking(path, "", &stderr); err != nil || !strings.Contains(stderr.String(), "Removed stale markers") {
		t.Errorf("unmark: %v %q", err, stderr.String())
	}
}

func TestFindDrawioFileOfAMissingDirectory(t *testing.T) {
	if got := findDrawioFile(filepath.Join(t.TempDir(), "gone", "m.jsonc"), ""); got != "" {
		t.Errorf("%q", got)
	}
}

func TestStaleThroughTheCommandLine(t *testing.T) {
	old := strings.Replace(staleTestModel, `"title": "User",`, `"title": "User", "lastModified": "2020-01-01T00:00:00Z",`, 1)
	path := filepath.Join(t.TempDir(), "architecture.jsonc")
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	drawio := filepath.Join(filepath.Dir(path), "architecture.drawio")
	good := `<mxfile><diagram id="d" name="d"><mxGraphModel><root><mxCell id="0"/><mxCell id="1" parent="0"/>` +
		`<object bausteinsicht_id="user" id="v--user"><mxCell style="fillColor=#ffffff;" vertex="1" parent="1"/></object>` +
		`</root></mxGraphModel></diagram></mxfile>`
	if err := os.WriteFile(drawio, []byte(good), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"stale", "--model", path, "--days", "0", "--mark-drawio"},
		{"stale", "--model", path, "--unmark-drawio"},
		{"stale", "--model", path, "--format", "json"},
	} {
		if out, err := runIn(t, args...); err != nil {
			t.Errorf("%v: %v %q", args, err, out)
		}
	}
	for _, format := range []string{"text", "json"} {
		if err := executeImportCmdWithWriter(&failAfterWriter{}, "stale", "--model", path, "--format", format); err == nil {
			t.Errorf("%s: a failing output is an error", format)
		}
	}
}
