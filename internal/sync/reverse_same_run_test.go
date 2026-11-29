package sync

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// TestApplyReverse_ConnectorToAShapeImportedInTheSameRun (#773): a shape drawn
// in draw.io together with a connector to it. The element is imported, so the
// connector must be imported with it and not rejected for an endpoint that "does
// not exist in the model".
func TestApplyReverse_ConnectorToAShapeImportedInTheSameRun(t *testing.T) {
	m := &model.BausteinsichtModel{
		Specification: model.Specification{Elements: map[string]model.ElementKind{"container": {Notation: "Container"}}},
		Model:         map[string]model.Element{"a": {Kind: "container", Title: "A"}},
	}
	cs := &ChangeSet{
		DrawioElementChanges:      []ElementChange{{ID: "b", Type: Added, Field: "title", NewValue: "B"}},
		DrawioRelationshipChanges: []RelationshipChange{{From: "a", To: "b", Type: Added, NewValue: "uses"}},
	}

	r := ApplyReverse(cs, m, nil)

	if r.ElementsCreated != 1 || r.RelationshipsCreated != 1 {
		t.Fatalf("created %d elements and %d relationships, want 1 and 1 (warnings %v)", r.ElementsCreated, r.RelationshipsCreated, r.Warnings)
	}
	if len(m.Relationships) != 1 || m.Relationships[0].From != "a" || m.Relationships[0].To != "b" {
		t.Errorf("the model must have the relationship a -> b, got %+v", m.Relationships)
	}
	for _, w := range r.Warnings {
		if strings.Contains(w, "rejected") {
			t.Errorf("unexpected rejection: %s", w)
		}
	}
}

// TestApplyReverse_ConnectorToAnUnknownEndpointStaysRejected (#329, #773): the
// endpoint is neither in the model nor imported in the same run.
func TestApplyReverse_ConnectorToAnUnknownEndpointStaysRejected(t *testing.T) {
	m := &model.BausteinsichtModel{
		Model: map[string]model.Element{"a": {Kind: "container", Title: "A"}},
	}
	cs := &ChangeSet{
		DrawioRelationshipChanges: []RelationshipChange{{From: "a", To: "ghost", Type: Added, NewValue: "uses"}},
	}

	r := ApplyReverse(cs, m, nil)

	if r.RelationshipsCreated != 0 || len(m.Relationships) != 0 {
		t.Fatalf("a connector to an unknown element must be rejected, got %+v", m.Relationships)
	}
	found := false
	for _, w := range r.Warnings {
		found = found || strings.Contains(w, "rejected")
	}
	if !found {
		t.Errorf("the rejection must be reported, got %v", r.Warnings)
	}
}
