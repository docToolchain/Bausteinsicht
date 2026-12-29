package health

import (
	"fmt"
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

func TestScoresAreNeverBelowZero(t *testing.T) {
	m := &model.BausteinsichtModel{
		Specification: model.Specification{Elements: map[string]model.ElementKind{"container": {Notation: "C"}}},
		Model:         map[string]model.Element{},
	}
	// 25 elements of a kind that is not defined (conformance), 12 deprecated ones, 8 relationships from one element (complexity).
	for i := 0; i < 25; i++ {
		m.Model[fmt.Sprintf("u%d", i)] = model.Element{Kind: "undefined", Title: "U"}
	}
	for i := 0; i < 12; i++ {
		m.Model[fmt.Sprintf("d%d", i)] = model.Element{Kind: "container", Title: "D", Status: model.StatusDeprecated}
	}
	m.Model["hub"] = model.Element{Kind: "container", Title: "Hub", Description: "short"}
	m.Model["documented"] = model.Element{Kind: "container", Title: "Documented", Description: "a description that is longer than twenty characters"}
	for i := 0; i < 8; i++ {
		m.Relationships = append(m.Relationships, model.Relationship{From: "hub", To: fmt.Sprintf("u%d", i)})
	}
	for i := 0; i < 30; i++ {
		m.Relationships = append(m.Relationships, model.Relationship{From: fmt.Sprintf("u%d", i%25), To: fmt.Sprintf("d%d", i%12)})
	}

	score := NewAnalyzer(m).Analyze()
	byCat := map[ScoreCategory]CategoryScore{}
	for _, c := range score.Categories {
		byCat[c.Category] = c
		if c.Score < 0 {
			t.Errorf("%s: %v", c.Category, c.Score)
		}
	}
	if byCat[CategoryConformance].Score != 0 || byCat[CategoryDeprecation].Score != 0 {
		t.Errorf("many findings give 0, not less: %+v", byCat)
	}
	found := false
	for _, f := range byCat[CategoryComplexity].Findings {
		found = found || strings.Contains(f.Title, "High outgoing dependency count")
	}
	if !found {
		t.Errorf("an element with more than 5 outgoing relationships: %+v", byCat[CategoryComplexity].Findings)
	}
	if !strings.Contains(fmt.Sprint(byCat[CategoryDocumentation].Findings), "short description") {
		t.Errorf("a short description is a finding: %+v", byCat[CategoryDocumentation].Findings)
	}
}

func TestComplexityScoreStopsAtZero(t *testing.T) {
	m := &model.BausteinsichtModel{Model: map[string]model.Element{}}
	for i := 0; i < 40; i++ {
		id := fmt.Sprintf("e%d", i)
		m.Model[id] = model.Element{Kind: "k"}
		for j := 0; j < 6; j++ {
			m.Relationships = append(m.Relationships, model.Relationship{From: id, To: fmt.Sprintf("e%d", (i+j+1)%40)})
		}
	}
	flat, _ := model.FlattenElements(m)
	if got := NewAnalyzer(m).scoreComplexity(flat); got.Score != 0 {
		t.Errorf("40 hubs and a dense graph: %+v", got.Score)
	}
}
