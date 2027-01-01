package structurizr_test

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/importer/structurizr"
)

func TestImportSource_Tail(t *testing.T) {
	src := `workspace "w" {
  !identifiers hierarchical
  model {
    user = person "User" "d" "Tag1,Tag1"
    sys = softwareSystem "Sys" {
      web = container "Web" "d" "Go" "Tag1"
      api = container "API" "d" "Go" "Tag1"
      comp = component "Comp"
    }
    other = softwareSystem "Other" "d" "Tag1"
    user -> sys "uses"
    -> sys "from nowhere"
  }
  views {
    styles { }
    systemContext sys "ctx" {
      include *
      description "A context"
      exclude user
    }
    container sys "cont" {
      include *
      description "Containers"
    }
    component sys.web "comp-view" {
      include *
    }
    systemLandscape "land" {
      include user sys *
      autoLayout lr
    }
    container sys {
      include *
    }
  }
}`
	r, err := structurizr.ImportSource(src)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Model.Views["ctx"].Description; got != "A context" {
		t.Errorf("view description: %q", got)
	}
	if !hasWarning(r.Warnings, "relationship skipped (unresolved variable)") {
		t.Errorf("a relationship to an unknown variable: %v", r.Warnings)
	}
	if _, err := structurizr.ImportSource(`workspace { model { a = person "A" } views { component a "x" { include * } component sys.web "y" { include * } } }`); err != nil {
		t.Errorf("a component view of a scope without a parent: %v", err)
	}
	if _, err := structurizr.ImportSource("workspace { model { a = person \"A\" } } }"); err == nil || !strings.Contains(err.Error(), "parse") {
		t.Errorf("a closing brace without an opening one: %v", err)
	}
	empty, err := structurizr.ImportSource("workspace { }")
	if err != nil || empty.Model.Relationships == nil {
		t.Errorf("an empty workspace has empty relationships, not nil: %+v %v", empty, err)
	}
}
