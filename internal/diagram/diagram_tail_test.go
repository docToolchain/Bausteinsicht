package diagram

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// tooDeepModel has a view that cannot be resolved.
func tooDeepModel() *model.BausteinsichtModel {
	el := model.Element{Kind: "container", Title: "leaf"}
	for i := 0; i <= model.MaxElementDepth; i++ {
		el = model.Element{Kind: "container", Title: "n", Children: map[string]model.Element{"c": el}}
	}
	return &model.BausteinsichtModel{
		Model: map[string]model.Element{"root": el},
		Views: map[string]model.View{"v": {Title: "V", Include: []string{"**"}}},
	}
}

func TestEveryRendererReportsAViewThatCannotBeResolved(t *testing.T) {
	m := tooDeepModel()
	for name, render := range map[string]func() error{
		"plantuml": func() error { _, err := FormatView(m, "v", PlantUML); return err },
		"mermaid":  func() error { _, err := FormatView(m, "v", Mermaid); return err },
		"d2":       func() error { _, err := RenderD2(m, "v"); return err },
		"dot":      func() error { _, err := RenderDOT(m, "v"); return err },
		"html":     func() error { _, err := RenderHTML(m, "v"); return err },
		"unmapped": func() error { _, err := UnmappedKinds(m, "v"); return err },
		"all":      func() error { _, _, err := ExportAllViewsToMermaid(m); return err },
	} {
		if err := render(); err == nil || !strings.Contains(err.Error(), "nesting exceeds") {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, render := range map[string]func() error{
		"d2":       func() error { _, err := RenderD2(m, "nope"); return err },
		"dot":      func() error { _, err := RenderDOT(m, "nope"); return err },
		"html":     func() error { _, err := RenderHTML(m, "nope"); return err },
		"unmapped": func() error { _, err := UnmappedKinds(m, "nope"); return err },
	} {
		if err := render(); err == nil || !strings.Contains(err.Error(), `view "nope" not found`) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestRenderersOnElementsWithoutATitleAndRelationshipLabels(t *testing.T) {
	m := &model.BausteinsichtModel{
		Specification: model.Specification{Elements: map[string]model.ElementKind{"container": {Notation: "C"}}},
		Model: map[string]model.Element{
			"a": {Kind: "container"},
			"b": {Kind: "container", Title: "B"},
		},
		Relationships: []model.Relationship{
			{From: "a", To: "b"},                     // no label
			{From: "b", To: "a", Technology: "gRPC"}, // a technology only
			{From: "a", To: "a", Label: "l", Technology: "t"},
		},
		Views: map[string]model.View{"v": {Title: "V", Include: []string{"*"}}},
	}
	d2, err := RenderD2(m, "v")
	if err != nil || !strings.Contains(d2, `"a`) || !strings.Contains(d2, "a -> b\n") || !strings.Contains(d2, "[gRPC]") {
		t.Errorf("D2: %v\n%s", err, d2)
	}
	dot, err := RenderDOT(m, "v")
	if err != nil || !strings.Contains(dot, "a -> b\n") {
		t.Errorf("DOT: %v\n%s", err, dot)
	}
	// A view without relationships has no relationship section.
	m.Relationships = nil
	if dot, err := RenderDOT(m, "v"); err != nil || strings.Contains(dot, "->") {
		t.Errorf("DOT without relationships: %v\n%s", err, dot)
	}
	// A scope-less view writes the elements without a boundary; a scoped one writes the boundary.
	m.Relationships = []model.Relationship{{From: "a", To: "b", Label: "x"}}
	for _, f := range []Format{PlantUML, Mermaid} {
		out, err := FormatView(m, "v", f)
		if err != nil || strings.Contains(out, "Boundary") {
			t.Errorf("%v: %v\n%s", f, err, out)
		}
	}
	if (relEntry{Technology: "t"}).displayLabel() != "[t]" || (relEntry{Label: "l", Technology: "t"}).displayLabel() != "l [t]" {
		t.Error("displayLabel")
	}
}

func TestTagFilteringAndLevelWithElementsThatAreNotInTheModel(t *testing.T) {
	flat := map[string]*model.Element{"a": {Kind: "container", Tags: []string{"x"}}}
	if got := applyTagFiltering([]string{"a", "ghost"}, flat, []string{"x"}, nil); len(got) != 1 || got[0] != "a" {
		t.Errorf("only elements of the model: %v", got)
	}
	if got := detectLevel([]string{"ghost"}, flat, "", &model.Specification{}); got == "" {
		t.Errorf("the level of a view with an element that is not there: %q", got)
	}
}

func TestExportAllViewsOfTheModel(t *testing.T) {
	m := &model.BausteinsichtModel{
		Specification: model.Specification{Elements: map[string]model.ElementKind{"container": {Notation: "C"}}},
		Model:         map[string]model.Element{"a": {Kind: "container", Title: "A"}},
		Views:         map[string]model.View{"b": {Title: "B", Include: []string{"a"}}, "a": {Title: "A", Include: []string{"a"}}},
	}
	keys, diagrams, err := ExportAllViewsToMermaid(m)
	if err != nil || strings.Join(keys, ",") != "a,b" || len(diagrams) != 2 {
		t.Errorf("%v %v %v", keys, diagrams, err)
	}
}

func TestHTMLNodesWrapAndTitlesFallBackToTheID(t *testing.T) {
	m := &model.BausteinsichtModel{
		Specification: model.Specification{Elements: map[string]model.ElementKind{"container": {Notation: "C"}, "system": {Notation: "S"}}},
		Model: map[string]model.Element{
			"s": {Kind: "system", Title: "S", Children: map[string]model.Element{"k": {Kind: "container"}}},
		},
		Views: map[string]model.View{"v": {Title: "V", Scope: "s", Include: []string{"s.*"}}},
	}
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		m.Model[id] = model.Element{Kind: "container"}
	}
	m.Views["v"] = model.View{Title: "V", Scope: "s", Include: []string{"*", "s.*"}}
	m.Relationships = []model.Relationship{{From: "a", To: "b"}}
	out, err := RenderHTML(m, "v")
	if err != nil || !strings.Contains(out, `"title":"s.k"`) || !strings.Contains(out, `"y":200`) {
		t.Errorf("HTML: %v\n%s", err, out[:min(len(out), 400)])
	}
	// Two nodes at the same place have no direction between them.
	a, b := HTMLNode{X: 10, Y: 10}, HTMLNode{X: 10, Y: 10}
	if x, y := borderPoint(a, b); x != 90 || y != 50 {
		t.Errorf("the centre: %v %v", x, y)
	}
}

func TestWrapDiagramsLeavesOutViewsWithoutADiagram(t *testing.T) {
	out := WrapDiagramsInMarkdown([]string{"a", "missing", "empty"}, map[string]string{"a": "graph", "empty": ""}, map[string]string{"a": "Title A"})
	if !strings.Contains(out, "## Title A") || strings.Contains(out, "missing") || strings.Contains(out, "## empty") {
		t.Errorf("markdown:\n%s", out)
	}
}

func TestUnscopedViewsHaveNothingInsideABoundary(t *testing.T) {
	var b strings.Builder
	writeScopeSection(&b, model.View{}, boundary{}, []elemEntry{{ID: "x"}}, "", "  ", escapePlantUMLText)
	if b.Len() != 0 {
		t.Errorf("nothing is written: %q", b.String())
	}
}

func TestUnmappedKindsAreListedOnce(t *testing.T) {
	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{"a": {Kind: "weird"}, "b": {Kind: "weird"}, "c": {Kind: "other"}},
		Views: map[string]model.View{"v": {Title: "V", Include: []string{"*"}}},
	}
	got, err := UnmappedKinds(m, "v")
	if err != nil || len(got) != 2 {
		t.Errorf("unmapped kinds: %v %v", got, err)
	}
}
