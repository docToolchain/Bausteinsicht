package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// manualBlock returns the listing that follows the block title ("."+title) in
// the user manual.
func manualBlock(t *testing.T, title string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(findModuleRoot(t), "src", "docs", "manual", "user-manual.adoc"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "."+title {
			continue
		}
		var block []string
		open := false
		for _, l := range lines[i+1:] {
			if strings.TrimSpace(l) == "----" {
				if open {
					return strings.Join(block, "\n")
				}
				open = true
				continue
			}
			if open {
				block = append(block, l)
			}
		}
	}
	t.Fatalf("the user manual has no listing titled %q", title)
	return ""
}

// TestManualLandscapeExample (#807): "Landscape from several models" in the user
// manual describes the workspace feature with a configuration; the example must
// work against the current build, so the test takes the listing from the manual
// and runs it.
func TestManualLandscapeExample(t *testing.T) {
	bin := buildBinary(t)
	config := manualBlock(t, "landscape.jsonc")

	dir := t.TempDir()
	for _, team := range []string{"team-a", "team-b"} {
		if err := os.MkdirAll(filepath.Join(dir, team), 0o755); err != nil {
			t.Fatal(err)
		}
		runCLI(t, bin, filepath.Join(dir, team), "init")
	}
	if err := os.WriteFile(filepath.Join(dir, "landscape.jsonc"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	if out := runCLI(t, bin, dir, "workspace", "validate", "landscape.jsonc"); !strings.Contains(out, "valid") {
		t.Errorf("validate:\n%s", out)
	}
	if out := runCLI(t, bin, dir, "workspace", "list", "landscape.jsonc"); !strings.Contains(out, "team_a") || !strings.Contains(out, "team_b") {
		t.Errorf("list:\n%s", out)
	}
	runCLI(t, bin, dir, "workspace", "merge", "landscape.jsonc", "landscape-model.jsonc")
	if out := runCLI(t, bin, dir, "validate", "--model", "landscape-model.jsonc"); !strings.Contains(out, "valid") {
		t.Errorf("validate of the merged model:\n%s", out)
	}
	runCLI(t, bin, dir, "sync", "--model", "landscape-model.jsonc")

	// The manual says what the merged model contains.
	merged, err := os.ReadFile(filepath.Join(dir, "landscape-model.jsonc"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"team_a_customer", "b_onlineshop", `"landscape"`} {
		if !strings.Contains(string(merged), want) {
			t.Errorf("the merged model lacks %q", want)
		}
	}
}

// The manual names the commands and the files of the feature (#807).
func TestManualDescribesWorkspaces(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(findModuleRoot(t), "src", "docs", "manual", "user-manual.adoc"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"Landscape from several models", "bausteinsicht workspace validate", "bausteinsicht workspace merge",
		"workspace fetch", "bausteinsicht.lock", ".bausteinsicht-cache", "allowedHosts", "one model per directory",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the user manual does not mention %q", want)
		}
	}
}
