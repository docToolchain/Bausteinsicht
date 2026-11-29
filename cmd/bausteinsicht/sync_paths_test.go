package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func syncPathsCmd(t *testing.T, args ...string) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{Use: "x"}
	addSyncPathFlags(cmd, true)
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	return cmd
}

// TestResolveSyncPaths (#650): defaults next to the model, flags win, and a
// written path may not contain "..".
func TestResolveSyncPaths(t *testing.T) {
	model := filepath.Join("some", "dir", "foo.jsonc")

	drawio, state, err := resolveSyncPaths(syncPathsCmd(t), model)
	if err != nil || drawio != filepath.Join("some", "dir", "architecture.drawio") || state != filepath.Join("some", "dir", ".bausteinsicht-sync") {
		t.Errorf("defaults: %q %q %v", drawio, state, err)
	}

	drawio, state, err = resolveSyncPaths(syncPathsCmd(t, "--drawio", "foo.drawio", "--sync-state", "foo.state"), model)
	if err != nil || drawio != "foo.drawio" || state != "foo.state" {
		t.Errorf("flags: %q %q %v", drawio, state, err)
	}

	for _, flag := range []string{"--drawio", "--sync-state"} {
		_, _, err = resolveSyncPaths(syncPathsCmd(t, flag, "../x"), model)
		if err == nil || !strings.Contains(err.Error(), "directory traversal") || exitCodeOf(t, err) != 2 {
			t.Errorf("%s ../x must be refused with exit code 2: %v", flag, err)
		}
	}

	// A command without --sync-state (layout, export, overlay) gets the default.
	cmd := &cobra.Command{Use: "y"}
	addSyncPathFlags(cmd, false)
	if cmd.Flags().Lookup("sync-state") != nil {
		t.Error("withState=false must not add --sync-state")
	}
}

// A path given by flag that contains ".." is refused by every command that takes
// the flag, with exit code 2, before anything is read or written (#650).
func TestSyncPathFlagsRefuseDirectoryTraversal(t *testing.T) {
	dir := t.TempDir()
	modelPath := writeSampleModel(t, dir)
	for name, args := range map[string][]string{
		"sync":            {"sync", "--drawio", "../x.drawio"},
		"sync-state":      {"sync", "--sync-state", "../x.state"},
		"watch":           {"watch", "--drawio", "../x.drawio"},
		"layout":          {"layout", "--drawio", "../x.drawio"},
		"export":          {"export", "--drawio", "../x.drawio"},
		"overlay apply":   {"overlay", "apply", "m.json", "--drawio", "../x.drawio"},
		"overlay remove":  {"overlay", "remove", "--drawio", "../x.drawio"},
		"rename (drawio)": {"rename", "--id", "customer", "--to", "client", "--drawio", "../x.drawio"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := executeRootCmd(append(args, "--model", modelPath)...)
			if name == "rename (drawio)" {
				// The model is renamed; the migration reports the refused path and does not fail.
				if err != nil {
					t.Fatalf("rename: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "directory traversal") || exitCodeOf(t, err) != 2 {
				t.Errorf("want exit code 2 and a refused path, got %v", err)
			}
		})
	}
}

// The sync state remembers its model: "sync", "rename" and the sync cycle of
// "watch" refuse the state of another model and leave it as it is (#650).
func TestSyncStateOfAnotherModelIsRefusedInProcess(t *testing.T) {
	dir := t.TempDir()
	a := writeSampleModel(t, dir)
	if err := runInProcess("add", "view", "all", "--title", "All", "--include", "customer", "--model", a); err != nil {
		t.Fatal(err)
	}
	if err := runInProcess("sync", "--model", a); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	b := filepath.Join(dir, "other.jsonc")
	if err := os.WriteFile(b, data, 0o600); err != nil {
		t.Fatal(err)
	}
	statePath := filepath.Join(dir, ".bausteinsicht-sync")
	before, _ := os.ReadFile(statePath)

	_, err = executeRootCmd("sync", "--model", b)
	if err == nil || !strings.Contains(err.Error(), "belongs to the model "+filepath.Base(a)) || exitCodeOf(t, err) != 2 {
		t.Errorf("sync of another model: %v", err)
	}

	out, err := executeRootCmd("rename", "--model", b, "--id", "customer", "--to", "client")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if !strings.Contains(out, "was not migrated") || !strings.Contains(out, "--sync-state") {
		t.Errorf("rename must say that the state is not migrated:\n%s", out)
	}

	doSync(filepath.Base(b), b, filepath.Join(dir, "architecture.drawio"), statePath, "", false, "")

	if after, _ := os.ReadFile(statePath); string(after) != string(before) {
		t.Error("the state of the other model was changed")
	}
}

func TestOverlayDiagramPath(t *testing.T) {
	cmd := syncPathsCmd(t, "--drawio", "d.drawio")
	if got, err := overlayDiagramPath(cmd, "m.jsonc", "o.drawio"); err != nil || got != "o.drawio" {
		t.Errorf("--output wins: %q %v", got, err)
	}
	if got, err := overlayDiagramPath(cmd, "m.jsonc", ""); err != nil || got != "d.drawio" {
		t.Errorf("--drawio: %q %v", got, err)
	}
}
