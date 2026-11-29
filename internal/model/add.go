package model

import (
	"fmt"
)

// AddView creates a new view or merges fields into an existing view.
// For existing views:
// - --include elements are merged (deduplicated)
// - --title, --scope, --description are updated (if specified)
// Returns an error if:
// - View key is empty
// - Scope element doesn't exist (if specified)
// - Include elements don't exist (if specified)
func (m *BausteinsichtModel) AddView(key string, view View) error {
	if key == "" {
		return fmt.Errorf("view key must not be empty")
	}

	// Initialize views map if needed
	if m.Views == nil {
		m.Views = make(map[string]View)
	}

	if err := m.checkViewReferences(view); err != nil {
		return err
	}

	if existingView, exists := m.Views[key]; exists {
		m.Views[key] = mergeView(existingView, view)
	} else {
		// New view: use as-is
		m.Views[key] = view
	}
	return nil
}

// checkViewReferences returns an error if the scope or an include entry of view
// names an element that does not exist.
func (m *BausteinsichtModel) checkViewReferences(view View) error {
	// Validate scope exists (if specified)
	if view.Scope != "" {
		if _, err := Resolve(m, view.Scope); err != nil {
			return fmt.Errorf("scope %q not found: %w", view.Scope, err)
		}
	}

	// Validate all include elements exist
	for _, include := range view.Include {
		// Skip wildcard patterns — they're validated at render time
		if include == "" || include[len(include)-1] == '*' {
			continue
		}
		if _, err := Resolve(m, include); err != nil {
			return fmt.Errorf("include %q not found: %w", include, err)
		}
	}
	return nil
}

// mergeView keeps the fields of an existing view, overrides them with the ones
// that update sets, and merges the include lists: the existing order is kept and
// new entries are appended (deduplicated), so a saved model is not reordered.
func mergeView(existing, update View) View {
	if update.Title != "" {
		existing.Title = update.Title
	}
	if update.Scope != "" {
		existing.Scope = update.Scope
	}
	if update.Description != "" {
		existing.Description = update.Description
	}
	if update.Layout != "" {
		existing.Layout = update.Layout
	}
	seen := make(map[string]bool, len(existing.Include)+len(update.Include))
	for _, elem := range existing.Include {
		seen[elem] = true
	}
	for _, elem := range update.Include {
		if !seen[elem] {
			seen[elem] = true
			existing.Include = append(existing.Include, elem)
		}
	}
	return existing
}

// AddSpecificationElement adds an element kind to the specification.
// Returns an error if the element kind already exists.
func (m *BausteinsichtModel) AddSpecificationElement(key string, kind ElementKind) error {
	if key == "" {
		return fmt.Errorf("element key must not be empty")
	}

	if kind.Notation == "" {
		return fmt.Errorf("notation must not be empty")
	}

	// Initialize elements map if needed
	if m.Specification.Elements == nil {
		m.Specification.Elements = make(map[string]ElementKind)
	}

	// Check for duplicate
	if _, exists := m.Specification.Elements[key]; exists {
		return fmt.Errorf("element kind %q already exists in specification", key)
	}

	m.Specification.Elements[key] = kind

	return nil
}

// AddSpecificationRelationship adds a relationship kind to the specification.
// Returns an error if the relationship kind already exists.
func (m *BausteinsichtModel) AddSpecificationRelationship(key string, kind RelationshipKind) error {
	if key == "" {
		return fmt.Errorf("relationship key must not be empty")
	}

	if kind.Notation == "" {
		return fmt.Errorf("notation must not be empty")
	}

	// Check for duplicate
	if _, exists := m.Specification.Relationships[key]; exists {
		return fmt.Errorf("relationship kind %q already exists in specification", key)
	}

	// Initialize relationships map if needed
	if m.Specification.Relationships == nil {
		m.Specification.Relationships = make(map[string]RelationshipKind)
	}

	// Add relationship kind
	m.Specification.Relationships[key] = kind

	return nil
}
