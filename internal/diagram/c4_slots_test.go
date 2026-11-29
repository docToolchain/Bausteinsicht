package diagram

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// c4SlotsModel has a container and a person without technology, a component
// with one, and a container without a description either (#828).
func c4SlotsModel() *model.BausteinsichtModel {
	return &model.BausteinsichtModel{
		Specification: model.Specification{Elements: map[string]model.ElementKind{
			"actor":     {Notation: "Actor"},
			"container": {Notation: "Container", Container: true},
			"component": {Notation: "Component"},
		}},
		Model: map[string]model.Element{
			"user":   {Kind: "actor", Title: "User", Description: "Uses it"},
			"plain":  {Kind: "container", Title: "Plain", Description: "Does things"},
			"bare":   {Kind: "container", Title: "Bare"},
			"tech":   {Kind: "container", Title: "Tech", Description: "Has a stack", Technology: "Go"},
			"parser": {Kind: "component", Title: "Parser", Description: "Reads"},
		},
		Views: map[string]model.View{"v": {Title: "V", Include: []string{"*"}}},
	}
}

// In the C4 macros the third argument of Container and Component is the
// technology and the fourth is the description; Person and System take the
// description third. The description of an element without technology must not
// end up in the technology slot (#828).
func TestC4MacrosKeepTheDescriptionInItsSlot(t *testing.T) {
	for name, f := range map[string]Format{"plantuml": PlantUML, "mermaid": Mermaid} {
		t.Run(name, func(t *testing.T) {
			out, err := FormatView(c4SlotsModel(), "v", f)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{
				`Container(plain, "Plain", "", "Does things")`,
				`Component(parser, "Parser", "", "Reads")`,
				`Container(tech, "Tech", "Go", "Has a stack")`,
				`Person(user, "User", "Uses it")`,
			} {
				if !strings.Contains(out, want) {
					t.Errorf("%s output lacks %q:\n%s", name, want, out)
				}
			}
			// Without technology and description there is nothing after the title.
			if !strings.Contains(out, `Container(bare, "Bare")`) && !strings.Contains(out, `Container(bare, "Bare", "")`) {
				t.Errorf("%s output: the bare container is written as neither (id, title) nor (id, title, \"\"):\n%s", name, out)
			}
		})
	}
}
