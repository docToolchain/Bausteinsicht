package main

import (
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
