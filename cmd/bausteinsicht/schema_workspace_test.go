package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// #806: "schema generate --workspace" writes the schema of the workspace
// configuration, by default next to the model schema.
func TestSchemaGenerateWorkspaceInProcess(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if _, err := executeRootCmd("schema", "generate", "--workspace"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "schemas", "bausteinsicht-workspace.schema.json"))
	if err != nil || !strings.Contains(string(data), `"Bausteinsicht Workspace"`) || !strings.Contains(string(data), `"ModelRef"`) {
		t.Fatalf("default output: %v\n%s", err, data)
	}
	if _, err := executeRootCmd("schema", "generate"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "schemas", "bausteinsicht.schema.json")); !strings.Contains(string(data), `"Bausteinsicht Model"`) {
		t.Error("the model schema is still the default")
	}
}
