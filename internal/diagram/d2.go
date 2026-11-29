package diagram

import (
	"fmt"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// RenderD2 renders a view as a D2 diagram.
func RenderD2(m *model.BausteinsichtModel, viewKey string) (string, error) {
	v, err := prepareViewForRender(m, viewKey)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("direction: right\n\n")
	for _, id := range v.resolved {
		if elem := v.flat[id]; elem != nil {
			writeD2Node(&b, id, elem)
		}
	}
	writeD2Relationships(&b, v.rels)
	return b.String(), nil
}

// writeD2Node writes the node of one element with its styling.
func writeD2Node(b *strings.Builder, id string, elem *model.Element) {
	style := ColorForKind(elem.Kind)
	title := elem.Title
	if title == "" {
		title = id
	}

	// The kind goes into the label: D2 does not accept text after the quoted
	// label (#713).
	nodeLabel := escapeD2String(title)
	if elem.Kind != "" {
		nodeLabel = "\"" + escapeD2Inner(title) + "\\n[" + escapeD2Inner(elem.Kind) + "]\""
	}
	fmt.Fprintf(b, "%s: %s {\n", sanitizeD2ID(id), nodeLabel)
	fmt.Fprintf(b, "  shape: rectangle\n")
	fmt.Fprintf(b, "  style.fill: \"%s\"\n", style.Fill)
	fmt.Fprintf(b, "  style.stroke: \"%s\"\n", style.Stroke)
	if elem.Description != "" {
		fmt.Fprintf(b, "  note: %s\n", escapeD2String(elem.Description))
	}
	b.WriteString("}\n\n")
}

// writeD2Relationships writes the edges. Dashed ones use D2's edge style block
// (style.stroke-dash) — always paired with an explicit (possibly empty) label,
// since that's the documented/verified form for attaching a style block to an edge.
func writeD2Relationships(b *strings.Builder, rels []relEntry) {
	for _, r := range rels {
		fromID := sanitizeD2ID(r.From)
		toID := sanitizeD2ID(r.To)
		label := r.displayLabel()
		switch {
		case r.Dashed:
			fmt.Fprintf(b, "%s -> %s: %s {\n  style.stroke-dash: 3\n}\n", fromID, toID, escapeD2String(label))
		case label != "":
			fmt.Fprintf(b, "%s -> %s: %s\n", fromID, toID, escapeD2String(label))
		default:
			fmt.Fprintf(b, "%s -> %s\n", fromID, toID)
		}
	}
}

// sanitizeD2ID converts a dot-notation ID to a valid D2 identifier.
func sanitizeD2ID(id string) string {
	s := strings.ReplaceAll(id, ".", "_")
	s = strings.ReplaceAll(s, "-", "_")
	return s
}

// escapeD2String escapes a string for use in D2 string literals.
func escapeD2String(s string) string {
	return "\"" + escapeD2Inner(s) + "\""
}

// escapeD2Inner escapes s for the inside of a double-quoted D2 string.
func escapeD2Inner(s string) string {
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, "\"", "\\\"")
	s = strings.ReplaceAll(s, "\r\n", "\\n")
	s = strings.ReplaceAll(s, "\n", "\\n")
	return strings.ReplaceAll(s, "\r", "\\n")
}
