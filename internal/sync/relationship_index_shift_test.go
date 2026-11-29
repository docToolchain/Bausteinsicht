package sync

import (
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// TestRun_RemovingARelationshipInTheModelStaysRemoved (#760): a relationship
// between two elements is removed from the model (as `remove relationship`
// does). On the view page the relationship is drawn lifted, between the parent
// elements, and the lifted connector is still there at the next sync. It
// belongs to the relationship that was removed in the model, so it must go with
// it and must not be read back as a new relationship.
func TestRun_RemovingARelationshipInTheModelStaysRemoved(t *testing.T) {
	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{
			"a": {Kind: "container", Title: "A"},
			"p": {Kind: "container", Title: "P", Children: map[string]model.Element{
				"c": {Kind: "component", Title: "C"},
			}},
			"q": {Kind: "container", Title: "Q"},
		},
		Relationships: []model.Relationship{
			{From: "q", To: "a", Label: "first"},
			{From: "a", To: "p.c", Label: "x"},
		},
		Views: map[string]model.View{"v": {Title: "V", Include: []string{"a", "p", "q"}}},
	}
	doc := drawio.NewDocument()
	doc.AddPage("view-v", "V")
	ts := minimalTemplates(t)

	Run(m, doc, emptyState(), ts, map[string]bool{"view-v": true})
	state := savedState(t, m, doc)

	m.Relationships = m.Relationships[:1] // remove x; its lifted connector a -> p stays on the page

	for i := 1; i <= 2; i++ {
		result := Run(m, doc, state, ts, nil)
		if len(m.Relationships) != 1 || m.Relationships[0].Label != "first" {
			t.Fatalf("sync %d: the model must keep exactly relationship first, got %+v (reverse %+v)", i, m.Relationships, result.Reverse)
		}
		state = savedState(t, m, doc)
	}
}
