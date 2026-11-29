package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type workspaceSchema struct {
	Title                string                     `json:"title"`
	Required             []string                   `json:"required"`
	AdditionalProperties bool                       `json:"additionalProperties"`
	Properties           map[string]json.RawMessage `json:"properties"`
	Definitions          map[string]struct {
		Required             []string `json:"required"`
		AdditionalProperties *bool    `json:"additionalProperties"`
		Properties           map[string]struct {
			Type string   `json:"type"`
			Enum []string `json:"enum"`
		} `json:"properties"`
	} `json:"definitions"`
}

// TestSchemaGenerateWorkspace (#806): the workspace configuration has a JSON
// Schema like the model, so that the IDE completes its keys and flags a typo.
func TestSchemaGenerateWorkspace(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "schema", "generate", "--workspace", "--output", "ws.schema.json")
	data, err := os.ReadFile(filepath.Join(dir, "ws.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s workspaceSchema
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	if !strings.Contains(s.Title, "Workspace") {
		t.Errorf("title %q must name the workspace configuration", s.Title)
	}
	if s.AdditionalProperties {
		t.Error("the top level must set additionalProperties:false, so that a typo is flagged")
	}
	for _, key := range []string{"$schema", "workspace", "models", "crossModelRelationships", "views"} {
		if _, ok := s.Properties[key]; !ok {
			t.Errorf("property %q is missing", key)
		}
	}
	if !contains(s.Required, "workspace") || !contains(s.Required, "models") {
		t.Errorf("required = %v, want workspace and models", s.Required)
	}
	for name, props := range map[string][]string{
		"WorkspaceMetadata": {"name", "description", "allowedHosts"},
		"ModelRef":          {"id", "path", "source", "prefix", "elements", "depth"},
		"WorkspaceView":     {"title", "include-from", "include-kinds", "exclude-kinds", "description", "layout"},
	} {
		def, ok := s.Definitions[name]
		if !ok {
			t.Errorf("definition %s is missing", name)
			continue
		}
		if def.AdditionalProperties == nil || *def.AdditionalProperties {
			t.Errorf("%s must set additionalProperties:false", name)
		}
		for _, p := range props {
			if _, ok := def.Properties[p]; !ok {
				t.Errorf("%s has no property %q", name, p)
			}
		}
	}
	if got := s.Definitions["WorkspaceView"].Properties["layout"].Enum; strings.Join(got, ",") != "layered,grid,none" {
		t.Errorf("layout enum = %v, want layered, grid, none", got)
	}
	if def := s.Definitions["ModelRef"]; !contains(def.Required, "id") || contains(def.Required, "path") {
		t.Errorf("ModelRef.required = %v: id is required, path is not (path or source)", def.Required)
	}
}

// TestCommittedWorkspaceSchemaInSync (#806): schemas/bausteinsicht-workspace.schema.json
// is the output of `schema generate --workspace`.
func TestCommittedWorkspaceSchemaInSync(t *testing.T) {
	bin := buildBinary(t)
	dir := t.TempDir()
	runCLI(t, bin, dir, "schema", "generate", "--workspace", "--output", "ws.schema.json")
	generated, err := os.ReadFile(filepath.Join(dir, "ws.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	committed, err := os.ReadFile(filepath.Join(findModuleRoot(t), "schemas", "bausteinsicht-workspace.schema.json"))
	if err != nil {
		t.Fatalf("the committed schema is missing: %v", err)
	}
	if string(committed) != string(generated) {
		t.Error("schemas/bausteinsicht-workspace.schema.json is out of date; run `bausteinsicht schema generate --workspace --output schemas/bausteinsicht-workspace.schema.json`")
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
