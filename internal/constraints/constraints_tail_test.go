package constraints

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func tooDeepModel() *model.BausteinsichtModel {
	el := model.Element{Kind: "container", Title: "leaf"}
	for i := 0; i <= model.MaxElementDepth; i++ {
		el = model.Element{Kind: "container", Title: "n", Children: map[string]model.Element{"c": el}}
	}
	return &model.BausteinsichtModel{Model: map[string]model.Element{"root": el}}
}

// Every rule that reads the flattened model reports a model that is too deep as a violation.
func TestRulesOnAModelThatIsTooDeep(t *testing.T) {
	m := tooDeepModel()
	for rule, c := range map[string]model.Constraint{
		"no-relationship":        {ID: "c1", Rule: "no-relationship", FromTag: "a", ToTag: "b"},
		"allowed-relationship":   {ID: "c2", Rule: "allowed-relationship", FromTag: "a", ToTag: "b"},
		"required-field":         {ID: "c3", Rule: "required-field", Tag: "a", Field: "title"},
		"no-circular-dependency": {ID: "c4", Rule: "no-circular-dependency"},
		"technology-allowed":     {ID: "c5", Rule: "technology-allowed", Tag: "a", Technologies: []string{"Go"}},
	} {
		m.Constraints = []model.Constraint{c}
		res := Evaluate(m)
		if res.Total != 1 || !strings.Contains(res.Violations[0].Message, "nesting exceeds") {
			t.Errorf("%s: %+v", rule, res.Violations)
		}
	}
}

func TestRequiredFieldOfEveryKind(t *testing.T) {
	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{"a": {Kind: "container", Tags: []string{"t"}}},
	}
	// Evaluate refuses an unsupported field before the rule runs; the rule itself says so, too.
	got := requiredField(model.Constraint{ID: "c1", Rule: "required-field", Tag: "t", Field: "colour", Description: "needs a colour"}, m)
	if len(got) != 1 || !strings.Contains(got[0].Message, `unsupported field "colour"`) {
		t.Errorf("violations: %+v", got)
	}
	for _, field := range []string{"title", "description", "technology"} {
		m.Constraints = []model.Constraint{{ID: "c-" + field, Rule: "required-field", Tag: "t", Field: field}}
		res := Evaluate(m)
		if res.Total != 1 || len(res.Violations[0].Elements) != 1 {
			t.Errorf("%s: %+v", field, res.Violations)
		}
	}
}

func TestSelectorsOfEveryForm(t *testing.T) {
	el := &model.Element{Kind: "k", Tags: []string{"x", "y"}}
	for name, c := range map[string]struct {
		sel      elementSelector
		describe string
		matches  bool
	}{
		"id":    {elementSelector{id: "a"}, `element "a"`, true},
		"tag":   {elementSelector{tag: "x"}, `"x" tag`, true},
		"tags":  {elementSelector{tags: []string{"q", "y"}}, "tagged [q, y]", true},
		"kind":  {elementSelector{kind: "k"}, `"k" kind`, true},
		"kinds": {elementSelector{kinds: []string{"j", "k"}}, "[j, k] kind", true},
		"unset": {elementSelector{}, "(unset)", false},
	} {
		if got := c.sel.describe(); got != c.describe {
			t.Errorf("%s: describe %q", name, got)
		}
		if got := c.sel.matches("a", el); got != c.matches {
			t.Errorf("%s: matches %v", name, got)
		}
		if name != "id" && c.sel.matches("a", nil) {
			t.Errorf("%s: an element that is not there matches nothing", name)
		}
	}
}
