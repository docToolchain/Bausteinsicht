package diff

import (
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestRelationshipLabelChangeAndNilElements(t *testing.T) {
	asIs := &model.ModelSnapshot{Relationships: []model.Relationship{{From: "a", To: "b", Label: "old"}, {From: "c", To: "d", Label: "same"}}}
	toBe := &model.ModelSnapshot{Relationships: []model.Relationship{{From: "a", To: "b", Label: "new"}, {From: "c", To: "d", Label: "same"}}}
	res := Compare(asIs, toBe)
	if len(res.Relationships) != 1 || res.Relationships[0].Type != ChangeChanged || res.Relationships[0].AsIs.Label != "old" || res.Relationships[0].ToBe.Label != "new" {
		t.Errorf("relationship changes: %+v", res.Relationships)
	}
	if !hasElementChanged(nil, &model.Element{}) || !hasElementChanged(&model.Element{}, nil) || hasElementChanged(&model.Element{Title: "x"}, &model.Element{Title: "x"}) {
		t.Error("hasElementChanged")
	}
	if fill, stroke := GetChangeColors(ChangeType("other")); fill != ColorUnchanged || stroke != "#999999" {
		t.Errorf("an unchanged element: %q %q", fill, stroke)
	}
}
