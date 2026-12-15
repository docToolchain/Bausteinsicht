package model

import (
	"fmt"
	"strings"
	"testing"
)

func errorMessages(errs []ValidationError) string {
	var b strings.Builder
	for _, e := range errs {
		fmt.Fprintf(&b, "%s: %s\n", e.Path, e.Message)
	}
	return b.String()
}

func baseModel() *BausteinsichtModel {
	return &BausteinsichtModel{
		Specification: Specification{
			Elements:      map[string]ElementKind{"container": {Notation: "Container"}},
			Relationships: map[string]RelationshipKind{"uses": {Notation: "uses"}},
		},
		Model: map[string]Element{"a": {Kind: "container", Title: "A"}, "b": {Kind: "container", Title: "B"}},
	}
}

func TestValidate_DynamicViewProblems(t *testing.T) {
	m := baseModel()
	m.DynamicViews = []DynamicView{
		{}, // no key, no title, no steps
		{Key: "k", Title: "T", Steps: []SequenceStep{
			{Index: 1, From: "a", To: "b", Type: "sync"},
			{Index: 1, From: "ghost", To: "b", Type: "sync"}, // a duplicate index and an unknown source
			{Index: 2, From: "a", To: "ghost", Type: "sync"},
		}},
	}
	got := errorMessages(Validate(m))
	for _, want := range []string{
		`missing required field "key"`, "missing required field", "must have at least one step",
		"duplicate step index 1", `from "ghost" does not resolve`, `to "ghost" does not resolve`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no error with %q:\n%s", want, got)
		}
	}
}

func TestValidate_PatternsDecisionsAndConstraints(t *testing.T) {
	m := baseModel()
	m.Specification.Patterns = map[string]PatternDefinition{
		"p": {
			Elements:      []PatternElement{{ID: "x"}, {ID: "y", Kind: "nokind"}},
			Relationships: []PatternRelationship{{Kind: ""}, {Kind: "nokind"}},
		},
	}
	m.Specification.Decisions = []DecisionRecord{{ID: "ADR-1", Status: ADRSuperseded}, {ID: "ADR-2", Status: ADRSuperseded}, {ID: "ADR-3"}}
	m.Model["a"] = Element{Kind: "container", Title: "A", Decisions: []string{"ADR-1", "ADR-404"}}
	m.Relationships = []Relationship{{From: "a", To: "b", Kind: "uses", Decisions: []string{"ADR-2", "ADR-404"}}}
	m.Constraints = []Constraint{{ID: "c1", Rule: "no-relationship"}, {ID: "c1", Rule: "no-relationship"}, {Rule: "no-relationship"}}

	res := ValidateWithWarnings(m)
	got := errorMessages(res.Errors)
	for _, want := range []string{
		`missing required field "kind"`, `unknown kind "nokind"`, `unknown relationship kind "nokind"`,
		`references unknown decision "ADR-404"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no error with %q:\n%s", want, got)
		}
	}
	if strings.Count(got, `unknown decision "ADR-404"`) != 2 {
		t.Errorf("both the element and the relationship are named:\n%s", got)
	}
	var warnings []string
	for _, w := range res.Warnings {
		warnings = append(warnings, w.Path+": "+w.Message)
	}
	joined := strings.Join(warnings, "\n")
	for _, want := range []string{`superseded decision "ADR-1"`, `superseded decision "ADR-2"`, `decision "ADR-3" is not referenced`} {
		if !strings.Contains(joined, want) {
			t.Errorf("no warning with %q:\n%s", want, joined)
		}
	}
}

func TestValidate_ElementNestingAndStaleDetection(t *testing.T) {
	deep := Element{Kind: "container", Title: "leaf"}
	for i := 0; i <= MaxElementDepth; i++ {
		deep = Element{Kind: "container", Title: "n", Children: map[string]Element{"c": deep}}
	}
	m := baseModel()
	m.Model["deep"] = deep
	if got := errorMessages(Validate(m)); !strings.Contains(got, "nesting exceeds maximum depth") {
		t.Errorf("a model that is too deep:\n%s", got)
	}

	for name, c := range map[string]struct {
		meta map[string]interface{}
		ok   bool
	}{
		"no meta":               {nil, true},
		"no threshold":          {map[string]interface{}{"staleDetection": map[string]interface{}{}}, true},
		"a whole number":        {map[string]interface{}{"staleDetection": map[string]interface{}{"thresholdDays": float64(30)}}, true},
		"zero":                  {map[string]interface{}{"staleDetection": map[string]interface{}{"thresholdDays": float64(0)}}, true},
		"negative":              {map[string]interface{}{"staleDetection": map[string]interface{}{"thresholdDays": float64(-1)}}, false},
		"fractional":            {map[string]interface{}{"staleDetection": map[string]interface{}{"thresholdDays": 1.5}}, false},
		"a string":              {map[string]interface{}{"staleDetection": map[string]interface{}{"thresholdDays": "30"}}, false},
		"staleDetection a list": {map[string]interface{}{"staleDetection": []interface{}{}}, true},
	} {
		mm := baseModel()
		mm.Meta = c.meta
		got := errorMessages(validateStaleDetection(mm))
		if (got == "") != c.ok {
			t.Errorf("%s: %q", name, got)
		}
	}
}
