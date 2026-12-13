package table

import (
	"strings"
	"testing"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// tooDeep returns a model whose elements are nested beyond model.MaxElementDepth,
// so that no view of it can be resolved.
func tooDeep() *model.BausteinsichtModel {
	el := model.Element{Kind: "k", Title: "leaf"}
	for i := 0; i <= model.MaxElementDepth; i++ {
		el = model.Element{Kind: "k", Title: "n", Children: map[string]model.Element{"c": el}}
	}
	return &model.BausteinsichtModel{
		Model: map[string]model.Element{"root": el},
		Views: map[string]model.View{"v": {Title: "V", Include: []string{"*"}}},
	}
}

func TestViewsThatCannotBeResolved(t *testing.T) {
	m := tooDeep()
	if _, err := FormatView(m, "v", Markdown); err == nil {
		t.Error("FormatView of an unresolvable view")
	}
	if _, err := FormatAllViews(m, Markdown); err == nil {
		t.Error("FormatAllViews of an unresolvable view")
	}
	if _, err := CollectRows(m, "v", false); err == nil {
		t.Error("CollectRows of one unresolvable view")
	}
	if _, err := CollectRows(m, "", false); err == nil {
		t.Error("CollectRows of all views, one unresolvable")
	}
	// The combined table skips a view it cannot resolve.
	out, err := FormatCombined(m, Markdown)
	if err != nil || strings.Count(out, "\n") != 4 { // title line, blank, header, separator
		t.Errorf("combined: %q %v", out, err)
	}
	if rows, err := CollectRows(m, "", true); err != nil || len(rows) != 0 {
		t.Errorf("combined rows: %v %v", rows, err)
	}
}
