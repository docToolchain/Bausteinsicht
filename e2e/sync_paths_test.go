package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// twoModels creates a directory with two models, a.jsonc and b.jsonc (copies of
// the init model, b with another system title), and returns it.
func twoModels(t *testing.T, bin string) string {
	t.Helper()
	dir := t.TempDir()
	runCLI(t, bin, dir, "init")
	data, err := os.ReadFile(filepath.Join(dir, "architecture.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"architecture.jsonc", "architecture.drawio", ".bausteinsicht-sync"} {
		_ = os.Remove(filepath.Join(dir, name))
	}
	for _, name := range []string{"a.jsonc", "b.jsonc"} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// TestSyncPathsCanBeChosen (#650): the diagram and the sync state of a model
// can be given with --drawio and --sync-state; two models in one directory with
// their own paths do not touch each other, and the default names stay unused.
func TestSyncPathsCanBeChosen(t *testing.T) {
	bin := buildBinary(t)
	dir := twoModels(t, bin)

	runCLI(t, bin, dir, "sync", "--model", "a.jsonc", "--drawio", "a.drawio", "--sync-state", "a.state")
	runCLI(t, bin, dir, "sync", "--model", "b.jsonc", "--drawio", "b.drawio", "--sync-state", "b.state")
	for _, f := range []string{"a.drawio", "a.state", "b.drawio", "b.state"} {
		if !exists(filepath.Join(dir, f)) {
			t.Errorf("%s was not written", f)
		}
	}
	for _, f := range []string{"architecture.drawio", ".bausteinsicht-sync"} {
		if exists(filepath.Join(dir, f)) {
			t.Errorf("%s was written although other paths were given", f)
		}
	}

	// A second sync of a is a no-op and leaves b alone.
	before, _ := os.ReadFile(filepath.Join(dir, "b.drawio"))
	if out := runCLI(t, bin, dir, "sync", "--model", "a.jsonc", "--drawio", "a.drawio", "--sync-state", "a.state"); !strings.Contains(out, "Already in sync") {
		t.Errorf("second sync of a:\n%s", out)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, "b.drawio")); string(after) != string(before) {
		t.Error("the sync of model a changed the diagram of model b")
	}

	// The other commands read and write the chosen diagram.
	if out := runCLI(t, bin, dir, "layout", "--model", "a.jsonc", "--drawio", "a.drawio"); !strings.Contains(out, "a.drawio") {
		t.Errorf("layout did not use a.drawio:\n%s", out)
	}
	if exists(filepath.Join(dir, "architecture.drawio")) {
		t.Error("layout created the default diagram")
	}
	runCLI(t, bin, dir, "rename", "--model", "a.jsonc", "--drawio", "a.drawio", "--sync-state", "a.state", "--id", "backoffice-user", "--to", "staff")
	if out := runCLI(t, bin, dir, "sync", "--model", "a.jsonc", "--drawio", "a.drawio", "--sync-state", "a.state"); !strings.Contains(out, "Already in sync") {
		t.Errorf("sync after the rename with custom paths is not a no-op:\n%s", out)
	}
}

// TestSyncStateOfAnotherModelIsRefused (#650): two models in one directory that
// use the default paths would share one diagram and one sync state. The state
// remembers its model; another model fails with a clear error instead of
// syncing against the wrong state.
func TestSyncStateOfAnotherModelIsRefused(t *testing.T) {
	bin := buildBinary(t)
	dir := twoModels(t, bin)

	runCLI(t, bin, dir, "sync", "--model", "a.jsonc")
	state, _ := os.ReadFile(filepath.Join(dir, ".bausteinsicht-sync"))

	out, code := runCLIAllowFail(t, bin, dir, "sync", "--model", "b.jsonc")
	if code != 2 {
		t.Fatalf("exit code %d, want 2:\n%s", code, out)
	}
	for _, want := range []string{"a.jsonc", "b.jsonc", "--sync-state"} {
		if !strings.Contains(out, want) {
			t.Errorf("the error must mention %q:\n%s", want, out)
		}
	}
	if after, _ := os.ReadFile(filepath.Join(dir, ".bausteinsicht-sync")); string(after) != string(state) {
		t.Error("the refused sync changed the state of the other model")
	}
	// The model that owns the state is not affected.
	if out := runCLI(t, bin, dir, "sync", "--model", "a.jsonc"); !strings.Contains(out, "Already in sync") {
		t.Errorf("sync of the owner:\n%s", out)
	}
}
