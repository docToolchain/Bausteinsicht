// Package structurizr converts a BausteinsichtModel to Structurizr DSL format.
package structurizr

import (
	"fmt"
	"sort"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// Export converts m to a Structurizr DSL workspace string.
//
// Variable names prefer the leaf key (e.g. "webApp") and fall back to the
// full dot-path-with-underscores ("orderSystem_webApp") only when the leaf
// key is ambiguous across the whole model. This ensures a clean roundtrip:
// re-importing the output reconstructs the same dot-paths.
func Export(m *model.BausteinsichtModel) string {
	flat, _ := model.FlattenElements(m)
	varMap := buildVarMap(flat)
	e := &exporter{m: m, flat: flat, varMap: varMap}

	// Validate views reference existing elements
	if err := e.validateViews(); err != nil {
		// Log validation error but continue export (warnings don't block output)
		// In production, this should be surfaced to user
		_ = err
	}

	var b strings.Builder
	b.WriteString("workspace {\n")
	b.WriteString("    model {\n")

	// Write root elements (sorted for deterministic output).
	for _, key := range sortedKeys(m.Model) {
		elem := m.Model[key]
		e.writeElement(&b, key, elem, "        ")
	}

	// Write global relationships.
	if len(m.Relationships) > 0 {
		b.WriteString("\n")
		for _, r := range m.Relationships {
			fromVar := varMap[r.From]
			toVar := varMap[r.To]
			if r.Technology != "" { // Structurizr: source -> destination "description" "technology"
				fmt.Fprintf(&b, "        %s -> %s \"%s\" \"%s\"\n", fromVar, toVar, escDQ(r.Label), escDQ(r.Technology))
			} else if r.Label != "" {
				fmt.Fprintf(&b, "        %s -> %s \"%s\"\n", fromVar, toVar, escDQ(r.Label))
			} else {
				fmt.Fprintf(&b, "        %s -> %s\n", fromVar, toVar)
			}
		}
	}

	b.WriteString("    }\n\n")
	b.WriteString("    views {\n")
	e.writeViews(&b, "        ")
	b.WriteString("    }\n")
	b.WriteString("}\n")

	return b.String()
}

type exporter struct {
	m      *model.BausteinsichtModel
	flat   map[string]*model.Element
	varMap map[string]string // dot-path → Structurizr variable name
}

// writeElement writes one element (and recursively its children) to b.
// dotPath is the full dot-separated path (e.g. "orderSystem.webApp").
// The variable name is looked up from e.varMap.
func (e *exporter) writeElement(b *strings.Builder, dotPath string, elem model.Element, indent string) {
	varName := e.varMap[dotPath]
	kind := toStructurizrKind(elem.Kind)
	title := escDQ(elem.Title)
	if title == "" {
		title = varName
	}
	args := elementArgs(kind, elem, title)
	var line strings.Builder
	fmt.Fprintf(&line, "%s%s = %s", indent, varName, kind)
	for _, a := range args {
		fmt.Fprintf(&line, " \"%s\"", a)
	}

	if len(elem.Children) > 0 {
		fmt.Fprintf(b, "%s {\n", line.String())
		for _, childKey := range sortedKeys(elem.Children) {
			childElem := elem.Children[childKey]
			childDotPath := dotPath + "." + childKey
			e.writeElement(b, childDotPath, childElem, indent+"    ")
		}
		fmt.Fprintf(b, "%s}\n", indent)
	} else {
		fmt.Fprintf(b, "%s\n", line.String())
	}
}

// elementArgs returns the quoted arguments of an element in the DSL.
// Structurizr: person/softwareSystem take name, description; container and
// component take name, description, technology. A technology without a
// description keeps its slot with an empty description.
func elementArgs(kind string, elem model.Element, title string) []string {
	desc := escDQ(elem.Description)
	tech := escDQ(elem.Technology)
	args := []string{title, desc}
	if hasTechnologySlot(kind) {
		args = append(args, tech)
	}
	for len(args) > 1 && args[len(args)-1] == "" {
		args = args[:len(args)-1]
	}
	if tech != "" && hasTechnologySlot(kind) && len(args) == 1 {
		args = []string{title, "", tech}
	}
	// The tags come after the technology slot, or after the description for
	// person and softwareSystem; the kinds external_system and datastore are
	// written as the tags that select them on import.
	if tags := exportTags(elem); len(tags) > 0 {
		slot := 2
		if hasTechnologySlot(kind) {
			slot = 3
		}
		for len(args) < slot {
			args = append(args, "")
		}
		args = append(args, escDQ(strings.Join(tags, ",")))
	}
	return args
}

// exportTags returns the tags of elem, the one that its kind stands for first.
func exportTags(elem model.Element) []string {
	var tags []string
	switch elem.Kind {
	case "external_system":
		tags = append(tags, "External")
	case "datastore":
		tags = append(tags, "Database")
	}
	return append(tags, elem.Tags...)
}

// hasTechnologySlot reports whether the Structurizr keyword takes a technology
// argument; person and softwareSystem do not (a third string would be a tag).
func hasTechnologySlot(kind string) bool {
	return kind == "container" || kind == "component"
}

func (e *exporter) writeViews(b *strings.Builder, indent string) {
	if len(e.m.Views) == 0 {
		return
	}
	for _, key := range sortedKeys(e.m.Views) {
		v := e.m.Views[key]
		e.writeOneView(b, key, v, indent)
	}
}

func (e *exporter) writeOneView(b *strings.Builder, key string, v model.View, indent string) {
	viewType := e.detectViewType(v)
	title := escDQ(v.Title)
	if title == "" {
		title = key
	}

	if viewType == "systemLandscape" || v.Scope == "" {
		fmt.Fprintf(b, "%ssystemLandscape \"%s\" \"%s\" {\n", indent, key, title)
	} else {
		scopeVar := e.varMap[v.Scope]
		if scopeVar == "" {
			// Scope exists in flat map (verified by detectViewType), use its variable name
			scopeVar = dotToVar(v.Scope)
		}
		fmt.Fprintf(b, "%s%s %s \"%s\" \"%s\" {\n", indent, viewType, scopeVar, key, title)
	}
	fmt.Fprintf(b, "%s    include *\n", indent)
	fmt.Fprintf(b, "%s}\n", indent)
}

// detectViewType returns the Structurizr view type keyword for v.
func (e *exporter) detectViewType(v model.View) string {
	if v.Scope == "" {
		return "systemLandscape"
	}
	scopeElem := e.flat[v.Scope]
	if scopeElem == nil {
		return "systemContext"
	}
	if isContainerKind(scopeElem.Kind) {
		// Scope is a container → component view (shows what's inside a container).
		return "component"
	}
	// System-kind scope: a view that shows something inside the system is a
	// container view, one that shows only its surroundings a context view.
	if resolved, err := model.ResolveView(e.m, &v); err == nil {
		for _, id := range resolved {
			if strings.HasPrefix(id, v.Scope+".") {
				return "container"
			}
		}
	}
	return "systemContext"
}

// toStructurizrKind maps a Bausteinsicht element kind to a Structurizr keyword.
func toStructurizrKind(kind string) string {
	switch kind {
	case "actor", "person":
		return "person"
	case "system", "external_system":
		return "softwareSystem"
	case "container", "ui", "mobile", "datastore", "queue", "filestore":
		return "container"
	case "component":
		return "component"
	default:
		return "softwareSystem"
	}
}

// isContainerKind reports whether kind is one of the Structurizr "container" equivalents.
func isContainerKind(kind string) bool {
	switch kind {
	case "container", "ui", "mobile", "datastore", "queue", "filestore":
		return true
	}
	return false
}

// buildVarMap assigns a Structurizr variable name to every element dot-path.
// Leaf keys are used when globally unique; otherwise the full
// dot-path-with-underscores is used to avoid collisions.
func buildVarMap(flat map[string]*model.Element) map[string]string {
	leafCount := make(map[string]int, len(flat))
	for id := range flat {
		parts := strings.Split(id, ".")
		leafCount[parts[len(parts)-1]]++
	}

	varMap := make(map[string]string, len(flat))
	for id := range flat {
		parts := strings.Split(id, ".")
		leaf := parts[len(parts)-1]
		if leafCount[leaf] == 1 {
			varMap[id] = leaf
		} else {
			varMap[id] = dotToVar(id)
		}
	}
	return varMap
}

// dotToVar converts a dot-path to a valid Structurizr variable name.
func dotToVar(path string) string {
	return strings.ReplaceAll(path, ".", "_")
}

// escDQ escapes backslashes, double quotes, and newlines for embedding in Structurizr string literals.
func escDQ(s string) string {
	// Escape backslash first (must be first to avoid double-escaping)
	s = strings.ReplaceAll(s, "\\", "\\\\")
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\n", `\n`)
	return s
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// validateViews checks that all elements referenced in views exist in the model.
func (e *exporter) validateViews() error {
	for viewKey, view := range e.m.Views {
		for _, elemID := range view.Include {
			if elemID == "*" {
				continue // Wildcard is always valid
			}
			// Check if element exists
			if _, exists := e.flat[elemID]; !exists {
				return fmt.Errorf("view %q includes non-existent element %q", viewKey, elemID)
			}
		}
	}
	return nil
}
