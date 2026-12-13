package structurizr_test

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/exporter/structurizr"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestExportOfUntitledElementsRelationshipsWithoutLabelAndUnknownScope(t *testing.T) {
	m := &model.BausteinsichtModel{
		Specification: model.Specification{Elements: map[string]model.ElementKind{"system": {Notation: "S"}}},
		Model: map[string]model.Element{
			"alpha": {Kind: "system"},
			"beta":  {Kind: "system", Title: "Beta"},
		},
		Relationships: []model.Relationship{
			{From: "alpha", To: "beta"},
			{From: "beta", To: "alpha", Label: "uses"},
		},
		Views: map[string]model.View{
			"untitled": {Scope: "ghost"},
		},
	}
	out := structurizr.Export(m)
	for _, want := range []string{
		`alpha = softwareSystem "alpha"`, // no title: the variable name
		"alpha -> beta\n",                // no label, no technology
		`beta -> alpha "uses"`,
		`systemContext ghost "untitled" "untitled"`, // no title: the key; the scope is not in the model
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}
