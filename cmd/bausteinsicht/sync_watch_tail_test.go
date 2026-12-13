package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// editTitleInDiagram changes the title of the customer in the diagram, so that the next sync has a reverse change.
func editTitleInDiagram(t *testing.T, drawioPath string) {
	t.Helper()
	data, err := os.ReadFile(drawioPath)
	if err != nil || !strings.Contains(string(data), "Customer") {
		t.Fatalf("the diagram does not show the customer: %v", err)
	}
	if err := os.WriteFile(drawioPath, []byte(strings.ReplaceAll(string(data), "Customer", "Buyer")), 0o600); err != nil {
		t.Fatal(err)
	}
}

func skipWithoutPermissions(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("read-only directories do not stop this user")
	}
}

func TestSyncAndWatchCycleFailuresAtEveryStep(t *testing.T) {
	skipWithoutPermissions(t)
	// The model cannot be saved after a reverse change.
	{
		modelPath, drawioPath, statePath := watchFixture(t)
		editTitleInDiagram(t, drawioPath)
		dir := filepath.Dir(modelPath)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		if err := runInProcess("sync", "--model", modelPath); err == nil {
			t.Error("sync: a model that cannot be saved")
		}
		doSync("architecture.jsonc", modelPath, drawioPath, statePath, "", false, "")
		_ = os.Chmod(dir, 0o700)
	}
	// The diagram cannot be saved: the model changed on its side.
	{
		modelPath, drawioPath, statePath := watchFixture(t)
		if err := runInProcess("update", "element", "--id", "customer", "--title", "Client", "--model", modelPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(drawioPath, 0o400); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(modelPath)
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		if err := runInProcess("sync", "--model", modelPath); err == nil {
			t.Error("sync: a diagram that cannot be saved")
		}
		doSync("architecture.jsonc", modelPath, drawioPath, statePath, "", false, "")
		_ = os.Chmod(dir, 0o700)
	}
	// The sync state is a directory and cannot be written.
	{
		modelPath, drawioPath, statePath := watchFixture(t)
		if err := os.Remove(statePath); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(statePath, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(statePath, "x"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_ = runInProcess("sync", "--model", modelPath, "--sync-state", statePath)
		doSync("architecture.jsonc", modelPath, drawioPath, statePath, "", false, "")
	}
}

func TestWatchCycleWithABrokenModelAndTemplate(t *testing.T) {
	modelPath, drawioPath, statePath := watchFixture(t)
	doSync("architecture.jsonc", modelPath, drawioPath, statePath, filepath.Join(t.TempDir(), "missing.drawio"), false, "")
	if err := os.WriteFile(modelPath, []byte("{ nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	doSync("architecture.jsonc", modelPath, drawioPath, statePath, "", false, "")
}

func TestWatchCommandRefusesMissingFiles(t *testing.T) {
	modelPath, drawioPath, _ := watchFixture(t)
	if _, err := runIn(t, "watch", "--model", filepath.Join(t.TempDir(), "missing.jsonc")); err == nil {
		t.Error("a missing model")
	}
	if err := os.Remove(drawioPath); err != nil {
		t.Fatal(err)
	}
	if _, err := runIn(t, "watch", "--model", modelPath); err == nil {
		t.Error("a missing diagram")
	}
}
