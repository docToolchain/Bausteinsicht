package diagram

import (
	"fmt"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// RenderDOT renders a view as a GraphViz DOT graph.
func RenderDOT(m *model.BausteinsichtModel, viewKey string) (string, error) {
	v, err := prepareViewForRender(m, viewKey)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("digraph \"" + escapeDOTText(v.view.Title) + "\" {\n")
	b.WriteString("  rankdir=LR\n")
	b.WriteString("  node [shape=box style=filled fontname=\"Arial\" fontsize=9]\n")
	b.WriteString("  edge [fontsize=8]\n\n")

	for _, id := range v.resolved {
		if elem := v.flat[id]; elem != nil {
			writeDOTNode(&b, id, elem)
		}
	}
	writeDOTRelationships(&b, v.rels)

	b.WriteString("}\n")
	return b.String(), nil
}

// writeDOTNode writes the node of one element.
func writeDOTNode(b *strings.Builder, id string, elem *model.Element) {
	style := ColorForKind(elem.Kind)
	label := elem.Title
	if elem.Title == "" {
		label = id
	}
	if elem.Kind != "" {
		label = label + "\n[" + elem.Kind + "]"
	}
	fmt.Fprintf(b, "  %s [label=\"%s\" fillcolor=\"%s\" color=\"%s\"]\n",
		sanitizeID(id), escapeDOTText(label), style.Fill, style.Stroke)
}

// writeDOTRelationships writes the edges, after a blank line if there are any.
func writeDOTRelationships(b *strings.Builder, rels []relEntry) {
	if len(rels) == 0 {
		return
	}
	b.WriteString("\n")
	for _, r := range rels {
		fromID := sanitizeID(r.From)
		toID := sanitizeID(r.To)
		var attrs []string
		if label := r.displayLabel(); label != "" {
			attrs = append(attrs, fmt.Sprintf("label=\"%s\"", escapeDOTText(label)))
		}
		if r.Dashed {
			attrs = append(attrs, `style="dashed"`)
		}
		if len(attrs) > 0 {
			fmt.Fprintf(b, "  %s -> %s [%s]\n", fromID, toID, strings.Join(attrs, " "))
		} else {
			fmt.Fprintf(b, "  %s -> %s\n", fromID, toID)
		}
	}
}
