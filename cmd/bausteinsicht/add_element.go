package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
	"github.com/spf13/cobra"
)

func newAddElementCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "element",
		Short: "Add an element to the model",
		RunE:  runAddElement,
	}

	cmd.Flags().String("id", "", "Unique identifier for the element (required)")
	cmd.Flags().String("kind", "", "Element kind as defined in specification (required)")
	cmd.Flags().String("title", "", "Display title (required)")
	cmd.Flags().String("parent", "", "Parent element ID (dot notation)")
	cmd.Flags().String("technology", "", "Technology description")
	cmd.Flags().String("description", "", "Element description")

	_ = cmd.MarkFlagRequired("id")
	_ = cmd.MarkFlagRequired("kind")
	_ = cmd.MarkFlagRequired("title")

	return cmd
}

func runAddElement(cmd *cobra.Command, args []string) error {
	id, _ := cmd.Flags().GetString("id")
	kind, _ := cmd.Flags().GetString("kind")
	title, _ := cmd.Flags().GetString("title")
	parent, _ := cmd.Flags().GetString("parent")
	technology, _ := cmd.Flags().GetString("technology")
	description, _ := cmd.Flags().GetString("description")

	modelPath, _ := cmd.Flags().GetString("model")
	format, _ := cmd.Flags().GetString("format")

	// Validate ID format. (#123)
	if !isValidKey(id) {
		return exitWithCode(
			fmt.Errorf("invalid element ID %q: must start with a letter and contain only letters, digits, hyphens, or underscores", id),
			1,
		)
	}

	// Validate title is not empty. (#124)
	if title == "" {
		return exitWithCode(fmt.Errorf("title must not be empty"), 1)
	}

	// Load model
	modelPath, err := resolveModelPath(modelPath)
	if err != nil {
		return err
	}

	unlock, err := lockModel(modelPath)
	if err != nil {
		return exitWithCode(err, 2)
	}
	defer unlock()

	m, err := model.Load(modelPath)
	if err != nil {
		return exitWithCode(fmt.Errorf("loading model: %w", err), 2)
	}

	// Validate kind
	if _, ok := m.Specification.Elements[kind]; !ok {
		return exitWithCode(
			fmt.Errorf("unknown element kind %q; valid kinds: %s", kind, validKinds(m)),
			1,
		)
	}

	elem := model.Element{
		Kind:        kind,
		Title:       title,
		Technology:  technology,
		Description: description,
	}
	fullID, err := insertElement(m, parent, id, elem)
	if err != nil {
		return err
	}

	// Save model — use comment-preserving insertion. (#122)
	if err := saveAddedElement(cmd.ErrOrStderr(), modelPath, m, fullID, parent, id, elem); err != nil {
		return exitWithCode(fmt.Errorf("saving model: %w", err), 2)
	}

	if format == "json" {
		out := map[string]string{
			"id":    fullID,
			"kind":  kind,
			"title": title,
		}
		if technology != "" {
			out["technology"] = technology
		}
		if description != "" {
			out["description"] = description
		}
		data, _ := json.Marshal(out)
		fmt.Println(string(data))
	} else {
		fmt.Printf("Added element '%s' (kind: %s) to model.\n", fullID, kind)
	}
	return nil
}

// insertElement adds the element to the model, under the parent (which must
// exist and be a container) or at the top level, and returns its full ID.
func insertElement(m *model.BausteinsichtModel, parent, id string, elem model.Element) (string, error) {
	if parent == "" {
		if _, exists := m.Model[id]; exists {
			return "", exitWithCode(fmt.Errorf("element %q already exists at top level", id), 1)
		}
		if m.Model == nil {
			m.Model = make(map[string]model.Element)
		}
		m.Model[id] = elem
		return id, nil
	}

	parentElem, err := model.Resolve(m, parent)
	if err != nil {
		return "", exitWithCode(fmt.Errorf("parent %q not found: %w", parent, err), 1)
	}
	if spec, ok := m.Specification.Elements[parentElem.Kind]; !ok || !spec.Container {
		return "", exitWithCode(
			fmt.Errorf("element %q (kind: %s) is not a container and cannot have children", parent, parentElem.Kind),
			1,
		)
	}
	if _, exists := parentElem.Children[id]; exists {
		return "", exitWithCode(fmt.Errorf("element %q already exists under %q", id, parent), 1)
	}
	addChildToParent(m, parent, id, elem)
	return parent + "." + id, nil
}

// addChildToParent adds the child below the parent with the given dot path. The
// caller has resolved the parent already, so every part of the path exists.
func addChildToParent(m *model.BausteinsichtModel, parentPath, childID string, child model.Element) {
	parts := splitDotPath(parentPath)
	m.Model[parts[0]] = withChild(m.Model[parts[0]], parts[1:], childID, child)
}

// withChild returns e with the child added below the element that path leads to.
func withChild(e model.Element, path []string, childID string, child model.Element) model.Element {
	if len(path) == 0 {
		if e.Children == nil {
			e.Children = make(map[string]model.Element)
		}
		e.Children[childID] = child
		return e
	}
	e.Children[path[0]] = withChild(e.Children[path[0]], path[1:], childID, child)
	return e
}

func splitDotPath(path string) []string {
	result := []string{}
	current := ""
	for _, c := range path {
		if c == '.' {
			if current != "" {
				result = append(result, current)
			}
			current = ""
		} else {
			current += string(c)
		}
	}
	if current != "" {
		result = append(result, current)
	}
	return result
}

// saveAddedElement saves a newly added element using comment-preserving
// insertion. (#122)
func saveAddedElement(w io.Writer, modelPath string, m *model.BausteinsichtModel, fullID, parent, id string, elem model.Element) error {
	// Compute indent depth: "model" is depth 1, each dot-path segment adds 2
	// (one for the parent element, one for "children").
	depth := 2 // "model" → "X" is at depth 2
	if parent != "" {
		depth += len(splitDotPath(parent)) * 2 // each parent level adds element + children
	}
	elemJSON := marshalElementJSON(elem, depth)

	// Build the object path for insertion.
	var objectPath []string
	if parent != "" {
		// Insert into the parent's "children" object.
		parts := splitDotPath(parent)
		objectPath = append([]string{"model"}, parts...)
		objectPath = append(objectPath, "children")
	} else {
		objectPath = []string{"model"}
	}

	// Falls back to a full save, announced on w, if patching fails.
	return savePatched(w, modelPath, m, func(data []byte) ([]byte, error) {
		return model.InsertObjectEntry(data, objectPath, id, elemJSON)
	})
}

// marshalElementJSON builds a formatted JSON object for an element.
// depth is the nesting depth of the entry key (e.g., 2 for "model.X",
// 4 for "model.X.children.Y"). Each level adds 2 spaces.
func marshalElementJSON(elem model.Element, depth int) string {
	fieldIndent := strings.Repeat(" ", (depth+1)*2)
	closeIndent := strings.Repeat(" ", depth*2)

	parts := []string{fmt.Sprintf(`"kind": %q`, elem.Kind)}
	parts = append(parts, fmt.Sprintf(`"title": %q`, elem.Title))
	if elem.Technology != "" {
		parts = append(parts, fmt.Sprintf(`"technology": %q`, elem.Technology))
	}
	if elem.Description != "" {
		parts = append(parts, fmt.Sprintf(`"description": %q`, elem.Description))
	}

	result := "{\n"
	for i, p := range parts {
		result += fieldIndent + p
		if i < len(parts)-1 {
			result += ","
		}
		result += "\n"
	}
	result += closeIndent + "}"
	return result
}

func validKinds(m *model.BausteinsichtModel) string {
	kinds := ""
	for k := range m.Specification.Elements {
		if kinds != "" {
			kinds += ", "
		}
		kinds += k
	}
	return kinds
}
