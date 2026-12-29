package template

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestBuildStyleShapeForms(t *testing.T) {
	g := NewGenerator(model.Specification{}, "")
	colors := ColorStyle{Fill: "#fff", Stroke: "#000"}
	for shape, want := range map[string]string{
		"shape=cylinder3": "shape=cylinder3", // already a shape= setting
		"cylinder3":       "shape=cylinder3", // a bare shape name
		"rounded=1":       "rounded=1",       // another setting, kept as it is
		"":                "",                // no shape
	} {
		style := g.buildStyle(ShapeConfig{Shape: shape}, colors)
		if want != "" && !strings.Contains(style, want) {
			t.Errorf("shape %q: %q", shape, style)
		}
	}
}

func TestGeneratorWithDefaultsAndSmallShapes(t *testing.T) {
	spec := model.Specification{Elements: map[string]model.ElementKind{"tiny": {Notation: "T"}}}
	g := NewGenerator(spec, "") // the default style
	if g.style != DefaultStyle {
		t.Errorf("default style: %q", g.style)
	}
	if out := g.Generate(); !strings.Contains(out, `bausteinsicht_template="tiny"`) {
		t.Errorf("a template for the kind:\n%s", out)
	}
	// A shape that is lower than the title and the technology cell leaves the description a minimum.
	KindShapes["smallkind"] = ShapeConfig{Shape: "rounded", Width: 100, Height: 30}
	defer delete(KindShapes, "smallkind")
	small := NewGenerator(model.Specification{Elements: map[string]model.ElementKind{"smallkind": {Notation: "S"}}}, "").Generate()
	if !strings.Contains(small, `height="18"`) {
		t.Errorf("a description cell of at least 18:\n%s", small)
	}
	if got := GridLayout([]string{"a", "b", "c"}, 0); len(got) != 3 || got[3-1].Position.Y != got[0].Position.Y {
		t.Errorf("a column count of 0 means 4 columns: %+v", got)
	}
}
