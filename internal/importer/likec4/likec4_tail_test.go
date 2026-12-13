package likec4_test

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/importer/likec4"
)

func TestImportSource_Tail(t *testing.T) {
	src := `specification {
  element actor
  element system
}
model {
  stray "not an element"
  a = actor "A"
  s = system "S" {
    description "with a description"
    unknownproperty "ignored"
  }
  -> s "from nowhere"
}
views {
  view main of s {
    description "a view of s"
    include *
  }
  view {
    include *
  }
  view {
    include *
  }
}`
	r, err := likec4.ImportSource(src)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, v := range r.Model.Views {
		found = found || v.Description == "a view of s"
	}
	if !found {
		t.Errorf("a view description is kept: %+v", r.Model.Views)
	}
	if _, ok := r.Model.Views["view"]; !ok {
		t.Errorf("an unscoped anonymous view is called view: %+v", r.Model.Views)
	}
	joined := strings.Join(r.Warnings, "\n")
	if !strings.Contains(joined, "relationship skipped (unresolved variable)") {
		t.Errorf("a relationship without a source: %v", r.Warnings)
	}
	if _, err := likec4.ImportSource("model { }\n}"); err == nil || !strings.Contains(err.Error(), "parse") {
		t.Errorf("a closing brace without an opening one: %v", err)
	}
	empty, err := likec4.ImportSource("model { }")
	if err != nil || empty.Model.Relationships == nil {
		t.Errorf("an empty model has empty relationships, not nil: %+v %v", empty, err)
	}
}
