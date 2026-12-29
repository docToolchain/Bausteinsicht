package search

import (
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestSearchOfAModelThatIsTooDeepFindsNothing(t *testing.T) {
	el := model.Element{Kind: "k"}
	for i := 0; i <= model.MaxElementDepth; i++ {
		el = model.Element{Kind: "k", Children: map[string]model.Element{"c": el}}
	}
	got := Run("anything", &model.BausteinsichtModel{Model: map[string]model.Element{"root": el}}, Options{})
	if got.Total != 0 || got.Results == nil {
		t.Errorf("%+v", got)
	}
}

func TestRelationshipsShowTheIDWhenAnEndIsNotInTheModel(t *testing.T) {
	m := &model.BausteinsichtModel{
		Model:         map[string]model.Element{"a": {Kind: "k", Title: "Alpha"}},
		Relationships: []model.Relationship{{From: "a", To: "ghost", Label: "uses"}},
	}
	got := Run("ghost", m, Options{Type: ResultRelationship})
	if got.Total != 1 {
		t.Errorf("a relationship to an element that is not there is found by its ID: %+v", got)
	}
}

func TestContainsAndTagsMatchedOnce(t *testing.T) {
	if !contains([]string{"a", "b"}, "b") || contains([]string{"a"}, "z") || contains(nil, "a") {
		t.Error("contains")
	}
	score, matched := scoreElement("id", "Title", "", "", "kind", []string{"alpha", "alpha-two"}, []string{"alpha"})
	count := 0
	for _, m := range matched {
		if m == "tags" {
			count++
		}
	}
	if score == 0 || count != 1 {
		t.Errorf("two tags that match give the field once: %d %v", score, matched)
	}
}
