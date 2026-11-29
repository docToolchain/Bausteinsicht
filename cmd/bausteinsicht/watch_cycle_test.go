package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// watchFixture is a synced project with one view, as doSync finds it.
func watchFixture(t *testing.T) (modelPath, drawioPath, statePath string) {
	t.Helper()
	dir := t.TempDir()
	modelPath = writeSampleModel(t, dir)
	if err := runInProcess("add", "view", "all", "--title", "All", "--include", "customer", "--model", modelPath); err != nil {
		t.Fatal(err)
	}
	if err := runInProcess("sync", "--model", modelPath); err != nil {
		t.Fatal(err)
	}
	return modelPath, filepath.Join(dir, "architecture.drawio"), filepath.Join(dir, ".bausteinsicht-sync")
}

func TestWatchCycleRecreatesEmptyDiagramAndExportsMermaid(t *testing.T) {
	modelPath, drawioPath, statePath := watchFixture(t)
	if err := os.WriteFile(drawioPath, []byte("<mxfile></mxfile>"), 0o600); err != nil {
		t.Fatal(err)
	}
	mermaid := filepath.Join(filepath.Dir(modelPath), "views.md")

	doSync("architecture.jsonc", modelPath, drawioPath, statePath, "", true, mermaid)

	data, err := os.ReadFile(drawioPath)
	if err != nil || !strings.Contains(string(data), "view-all") {
		t.Errorf("the empty diagram must be recreated with the page of the view: %v", err)
	}
	if md, err := os.ReadFile(mermaid); err != nil || !strings.Contains(string(md), "mermaid") {
		t.Errorf("the Mermaid file must be written: %v", err)
	}
}

func TestWatchCycleStopsOnBrokenDiagramAndState(t *testing.T) {
	modelPath, drawioPath, statePath := watchFixture(t)

	if err := os.WriteFile(statePath, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	doSync("architecture.jsonc", modelPath, drawioPath, statePath, "", false, "")
	if got, _ := os.ReadFile(statePath); string(got) != "not json" {
		t.Error("an unreadable state must stop the cycle without writing")
	}

	if err := os.WriteFile(drawioPath, []byte("not xml"), 0o600); err != nil {
		t.Fatal(err)
	}
	doSync("architecture.jsonc", modelPath, drawioPath, statePath, "", false, "")
	if got, _ := os.ReadFile(drawioPath); string(got) != "not xml" {
		t.Error("an unreadable diagram must stop the cycle without writing")
	}
}

func TestWatchMermaidExportFailureIsOnlyAWarning(t *testing.T) {
	modelPath, drawioPath, statePath := watchFixture(t)
	// The output is a directory, so the file cannot be written.
	doSync("architecture.jsonc", modelPath, drawioPath, statePath, "", true, t.TempDir())
}

func TestSyncVerboseMermaidAndRecreatedDiagram(t *testing.T) {
	modelPath, drawioPath, statePath := watchFixture(t)
	mermaid := filepath.Join(filepath.Dir(modelPath), "views.md")

	// A missing diagram is recreated and the stale state is dropped.
	if err := os.Remove(drawioPath); err != nil {
		t.Fatal(err)
	}
	out, err := executeRootCmd("sync", "--model", modelPath, "--verbose", "--mermaid", "--mermaid-output", mermaid)
	if err != nil {
		t.Fatalf("sync: %v\n%s", err, out)
	}
	for _, want := range []string{"recreating from template", "Exporting Mermaid", "Forward sync:"} {
		if !strings.Contains(out, want) {
			t.Errorf("verbose sync output lacks %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(mermaid); err != nil {
		t.Errorf("the Mermaid file must be written: %v", err)
	}
	if _, err := os.Stat(statePath); err != nil {
		t.Errorf("the state must be saved again: %v", err)
	}

	// A Mermaid file that cannot be written is only a warning.
	out, err = executeRootCmd("sync", "--model", modelPath, "--mermaid", "--mermaid-output", t.TempDir())
	if err != nil || !strings.Contains(out, "Failed to write Mermaid file") {
		t.Errorf("unwritable Mermaid file: %v\n%s", err, out)
	}
}
