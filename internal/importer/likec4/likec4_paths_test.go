package likec4_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/importer/likec4"
)

func importC4(t *testing.T, src string) (*likecResult, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "model.c4")
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := likec4.Import(path)
	if err != nil {
		return nil, err
	}
	return &likecResult{keys: keysOf(r.Model.Model), warnings: r.Warnings, views: len(r.Model.Views), rels: len(r.Model.Relationships)}, nil
}

type likecResult struct {
	keys     map[string]bool
	warnings []string
	views    int
	rels     int
}

func keysOf[V any](m map[string]V) map[string]bool {
	out := map[string]bool{}
	for k := range m {
		out[k] = true
	}
	return out
}

func TestImport_ElementWithoutAVariableAndUnknownBlocks(t *testing.T) {
	r, err := importC4(t, `specification {
  element person
  element system
  element
  relationship uses
}
model {
  person "Customer Service" {
    title "Support"
    description "Answers questions"
    technology "phone"
    tags a b
    unknownthing "ignored"
  }
  other = system "Other"
  other -> ghost "Calls"
}
views {
  view first of other { include * }
  view second of other { include * }
  view { include * }
  view { include * }
  view extra { title "Extra" description "More" include other }
  notaview something
}
`)
	if err != nil {
		t.Fatal(err)
	}
	if !r.keys["customer_service"] || !r.keys["other"] {
		t.Errorf("an element without a variable gets its slug as key: %v", r.keys)
	}
	if !strings.Contains(strings.Join(r.warnings, "\n"), "element has no variable name") {
		t.Errorf("warnings: %v", r.warnings)
	}
	if r.views != 5 {
		t.Errorf("two named views, two without a key (numbered) and one with a description (%d views)", r.views)
	}
}

func TestImport_Errors(t *testing.T) {
	dir := t.TempDir()
	if _, err := likec4.Import(filepath.Join(dir, "missing.c4")); err == nil || !strings.Contains(err.Error(), "reading") {
		t.Errorf("a missing file: %v", err)
	}
	path := filepath.Join(dir, "cut.c4")
	if err := os.WriteFile(path, []byte(`model { user = person "Unterminated`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := likec4.Import(path); err == nil {
		t.Error("an unterminated string must be an error")
	}
}

func TestImport_EmptyModelHasEmptyCollections(t *testing.T) {
	r, err := importC4(t, "model {}\n")
	if err != nil || r.rels != 0 || r.views != 0 || len(r.keys) != 0 {
		t.Errorf("empty model: %+v %v", r, err)
	}
}
