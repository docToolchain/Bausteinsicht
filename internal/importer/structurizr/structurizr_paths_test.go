package structurizr_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/importer/structurizr"
)

func importDSL(t *testing.T, files map[string]string) (dir string, main string) {
	t.Helper()
	dir = t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir, filepath.Join(dir, "workspace.dsl")
}

func hasWarning(warnings []string, part string) bool {
	for _, w := range warnings {
		if strings.Contains(w, part) {
			return true
		}
	}
	return false
}

func TestImport_IncludesThatCannotBeHonored(t *testing.T) {
	_, path := importDSL(t, map[string]string{
		"workspace.dsl": `workspace "w" {
  !include https://example.com/other.dsl
  !include missing.dsl
  !include a.dsl
  model {
    user = person "User"
  }
}`,
		"a.dsl": "!include b.dsl\n",
		"b.dsl": "!include a.dsl\n",
	})
	result, err := structurizr.Import(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"HTTP includes not supported", "cannot read missing.dsl", "circular include ignored"} {
		if !hasWarning(result.Warnings, want) {
			t.Errorf("no warning with %q in %v", want, result.Warnings)
		}
	}
	if _, ok := result.Model.Model["user"]; !ok {
		t.Error("the model is imported although the includes were not")
	}
}

func TestImport_ElementsVariablesTagsAndProperties(t *testing.T) {
	_, path := importDSL(t, map[string]string{
		"workspace.dsl": `workspace "w" {
  model {
    user = person "User" "A user"
    enterprise "Company" {
      shop = softwareSystem "Shop" {
        description "The shop"
        technology "Go"
        tags "Internal,Core" "Core"
        properties {
          owner "team-a"
          empty
        }
        api = container "API"
        ghost -> api "calls"
      }
    }
    group "Partners" {
      pay = softwareSystem "Payment"
    }
    softwareSystem "No Variable Here"
    user -> shop "uses"
    user -> nowhere "lost"
  }
  views {
    systemContext shop "ctx" "Context" {
      include *
      exclude pay
      title "Shop context"
    }
    container shop "containers" {
      include **
      include user shop.api
    }
  }
}`,
	})
	result, err := structurizr.Import(path)
	if err != nil {
		t.Fatal(err)
	}
	m := result.Model
	shop, ok := m.Model["shop"]
	if !ok || shop.Description != "The shop" || shop.Technology != "Go" || shop.Metadata["owner"] != "team-a" {
		t.Errorf("shop (inside an enterprise): %+v", shop)
	}
	if _, ok := m.Model["pay"]; !ok {
		t.Error("an element in a group is imported at the level of the group")
	}
	if _, ok := m.Model["no_variable_here"]; !ok {
		t.Errorf("an element without a variable gets its slug as key: %v", m.Model)
	}
	if !hasWarning(result.Warnings, "element has no variable name") {
		t.Errorf("warnings: %v", result.Warnings)
	}
	// A variable that is not defined stays as it is: validate reports it later.
	dangling := false
	for _, r := range m.Relationships {
		dangling = dangling || (r.From == "user" && r.To == "nowhere")
	}
	if !dangling {
		t.Errorf("the relationship to an unknown variable is kept: %v", m.Relationships)
	}
	if len(m.Views) != 2 {
		t.Errorf("views: %v", m.Views)
	}
	for _, v := range m.Views {
		if v.Title == "Shop context" && (len(v.Exclude) != 1 || v.Exclude[0] != "pay") {
			t.Errorf("the exclude of the view: %+v", v)
		}
	}
}

func TestImport_ModelAndViewsWithoutAWorkspaceBlock(t *testing.T) {
	_, path := importDSL(t, map[string]string{
		"workspace.dsl": `model {
  user = person "User"
}
views {
  systemContext user "ctx" {
    include *
  }
}`,
	})
	result, err := structurizr.Import(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := result.Model.Model["user"]; !ok || len(result.Model.Views) != 1 {
		t.Errorf("model and views at the top level: %+v", result.Model)
	}
}

func TestImport_Errors(t *testing.T) {
	dir := t.TempDir()
	if _, err := structurizr.Import(filepath.Join(dir, "missing.dsl")); err == nil || !strings.Contains(err.Error(), "reading") {
		t.Errorf("a missing file: %v", err)
	}
	for name, src := range map[string]string{
		"unterminated.dsl": `workspace "w" { model { user = person "User` + "\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := structurizr.Import(path); err == nil {
			t.Errorf("%s must be an error", name)
		}
	}
}
