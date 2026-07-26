package constraints

import (
	"fmt"
	"sort"
	"strings"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// elementSelector describes how a constraint targets elements: by exact ID,
// by tag, by an any-of tag allow-list, by kind, or by an any-of kind
// allow-list — checked in that order of specificity (#542). Whichever field
// is non-empty is used; if none is set, matches nothing (a constraint that
// leaves every selector field empty is a misconfiguration, not a
// match-everything wildcard).
//
// Single-value fields (id/tag/kind) serve no-relationship's from/to sides
// and required-field's element selector. The allow-list fields (tags/kinds)
// additionally serve allowed-relationship's "from" side, where an element is
// allowed if it has ANY of the listed tags/kinds.
type elementSelector struct {
	id    string
	tag   string
	tags  []string
	kind  string
	kinds []string
}

func (s elementSelector) describe() string {
	switch {
	case s.id != "":
		return fmt.Sprintf("element %q", s.id)
	case s.tag != "":
		return fmt.Sprintf("%q tag", s.tag)
	case len(s.tags) > 0:
		return fmt.Sprintf("tagged [%s]", strings.Join(s.tags, ", "))
	case s.kind != "":
		return fmt.Sprintf("%q kind", s.kind)
	case len(s.kinds) > 0:
		return fmt.Sprintf("[%s] kind", strings.Join(s.kinds, ", "))
	default:
		return "(unset)"
	}
}

func (s elementSelector) matches(elemID string, el *model.Element) bool {
	switch {
	case s.id != "":
		return elemID == s.id
	case s.tag != "":
		return el != nil && hasTag(el.Tags, s.tag)
	case len(s.tags) > 0:
		return el != nil && hasAnyTag(el.Tags, s.tags)
	case s.kind != "":
		return el != nil && el.Kind == s.kind
	case len(s.kinds) > 0:
		return el != nil && contains(s.kinds, el.Kind)
	default:
		return false
	}
}

// contains reports whether items contains target.
func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

// hasTag reports whether tags contains tag.
func hasTag(tags []string, tag string) bool { return contains(tags, tag) }

// hasAnyTag reports whether tags contains any element of candidates.
func hasAnyTag(tags, candidates []string) bool {
	for _, c := range candidates {
		if hasTag(tags, c) {
			return true
		}
	}
	return false
}

// noRelationship enforces that no relationship exists from any element
// matching the "from" selector to any element matching the "to" selector.
func noRelationship(c model.Constraint, m *model.BausteinsichtModel) []Violation {
	flat, err := model.FlattenElements(m)
	if err != nil {
		return []Violation{{ConstraintID: c.ID, Message: err.Error()}}
	}
	from := elementSelector{id: c.From, tag: c.FromTag, kind: c.FromKind}
	to := elementSelector{id: c.To, tag: c.ToTag, kind: c.ToKind}

	var bad []string
	for _, rel := range m.Relationships {
		if from.matches(rel.From, flat[rel.From]) && to.matches(rel.To, flat[rel.To]) {
			bad = append(bad, fmt.Sprintf("%s → %s", rel.From, rel.To))
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return []Violation{{
		ConstraintID: c.ID,
		Message:      withDescription(c, fmt.Sprintf("%s must not relate to %s", from.describe(), to.describe())),
		Elements:     bad,
	}}
}

// allowedRelationship enforces that only elements matching the "from"
// allow-list selector may have relationships pointing to elements matching
// the "to" selector. The "from" side additionally supports FromTags/FromKinds
// (any-of allow-lists), on top of the single-value From/FromTag/FromKind
// selectors shared with no-relationship.
func allowedRelationship(c model.Constraint, m *model.BausteinsichtModel) []Violation {
	flat, err := model.FlattenElements(m)
	if err != nil {
		return []Violation{{ConstraintID: c.ID, Message: err.Error()}}
	}
	from := elementSelector{id: c.From, tag: c.FromTag, tags: c.FromTags, kind: c.FromKind, kinds: c.FromKinds}
	to := elementSelector{id: c.To, tag: c.ToTag, kind: c.ToKind}

	var bad []string
	for _, rel := range m.Relationships {
		if to.matches(rel.To, flat[rel.To]) && !from.matches(rel.From, flat[rel.From]) {
			fromKind := ""
			if el := flat[rel.From]; el != nil {
				fromKind = el.Kind
			}
			bad = append(bad, fmt.Sprintf("%s (%s) → %s", rel.From, fromKind, rel.To))
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return []Violation{{
		ConstraintID: c.ID,
		Message:      withDescription(c, fmt.Sprintf("only %s may relate to %s", from.describe(), to.describe())),
		Elements:     bad,
	}}
}

// noOutgoingDependency enforces that no element matching the constraint's "from"
// selector is the source of any relationship. This models a "pure interface"
// role — e.g. a hexagonal port: it may be implemented and used by others, but
// must not itself depend on anything.
func noOutgoingDependency(c model.Constraint, m *model.BausteinsichtModel) []Violation {
	flat, err := model.FlattenElements(m)
	if err != nil {
		return []Violation{{ConstraintID: c.ID, Message: err.Error()}}
	}
	sel := elementSelector{id: c.From, tag: c.FromTag, tags: c.FromTags, kind: c.FromKind, kinds: c.FromKinds}

	var bad []string
	for _, rel := range m.Relationships {
		if sel.matches(rel.From, flat[rel.From]) {
			bad = append(bad, fmt.Sprintf("%s → %s", rel.From, rel.To))
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return []Violation{{
		ConstraintID: c.ID,
		Message:      fmt.Sprintf("%s: %s is an interface and must not have outgoing dependencies", c.Description, sel.describe()),
		Elements:     bad,
	}}
}

// requiredField enforces that all elements matching the constraint's element
// selector have the given field set to a non-empty value. Supported fields:
// "description", "technology", "title".
func requiredField(c model.Constraint, m *model.BausteinsichtModel) []Violation {
	flat, err := model.FlattenElements(m)
	if err != nil {
		return []Violation{{ConstraintID: c.ID, Message: err.Error()}}
	}
	sel := elementSelector{tag: c.Tag, kind: c.ElementKind}

	var bad []string
	for id, el := range flat {
		if !sel.matches(id, el) {
			continue
		}
		var missing bool
		switch c.Field {
		case "description":
			missing = el.Description == ""
		case "technology":
			missing = el.Technology == ""
		case "title":
			missing = el.Title == ""
		default:
			// Unsupported field name — return error violation immediately
			return []Violation{{
				ConstraintID: c.ID,
				Message:      withDescription(c, fmt.Sprintf("unsupported field %q (valid: description, technology, title)", c.Field)),
			}}
		}
		if missing {
			bad = append(bad, fmt.Sprintf("%s: missing %s", id, c.Field))
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return []Violation{{
		ConstraintID: c.ID,
		Message:      withDescription(c, fmt.Sprintf("elements matching %s must have %q set", sel.describe(), c.Field)),
		Elements:     bad,
	}}
}

// maxDepth enforces that no element is nested deeper than max levels.
// Root-level elements have depth 1.
func maxDepth(c model.Constraint, m *model.BausteinsichtModel) []Violation {
	var bad []string
	walkDepth(m.Model, "", 1, c.Max, &bad)
	sort.Strings(bad)
	if len(bad) == 0 {
		return nil
	}
	return []Violation{{
		ConstraintID: c.ID,
		Message:      withDescription(c, fmt.Sprintf("maximum nesting depth is %d", c.Max)),
		Elements:     bad,
	}}
}

// walkDepth collects the elements deeper than limit, named by their full ID
// (prefix is the ID of the parent plus a dot).
func walkDepth(elements map[string]model.Element, prefix string, depth, limit int, bad *[]string) {
	for id, el := range elements {
		full := prefix + id
		if depth > limit {
			*bad = append(*bad, fmt.Sprintf("%s (depth %d)", full, depth))
		}
		if len(el.Children) > 0 {
			walkDepth(el.Children, full+".", depth+1, limit, bad)
		}
	}
}

// noCircularDependency detects cycles in the relationship graph using DFS.
func noCircularDependency(c model.Constraint, m *model.BausteinsichtModel) []Violation {
	// Build adjacency list.
	adj := make(map[string][]string)
	flat, err := model.FlattenElements(m)
	if err != nil {
		return []Violation{{ConstraintID: c.ID, Message: err.Error()}}
	}
	for id := range flat {
		adj[id] = nil
	}
	for _, rel := range m.Relationships {
		adj[rel.From] = append(adj[rel.From], rel.To)
	}

	cycles := findCycles(adj)
	if len(cycles) == 0 {
		return nil
	}
	return []Violation{{
		ConstraintID: c.ID,
		Message:      withDescription(c, "circular dependencies detected"),
		Elements:     cycles,
	}}
}

// cycleFinder is a depth-first search that records the cycles it runs into.
type cycleFinder struct {
	adj     map[string][]string
	visited map[string]bool
	inStack map[string]bool
	cycles  []string
}

// findCycles returns the cycles of the graph as "a → b → a" strings.
func findCycles(adj map[string][]string) []string {
	f := &cycleFinder{adj: adj, visited: make(map[string]bool), inStack: make(map[string]bool)}
	for node := range adj {
		if !f.visited[node] {
			f.dfs(node, nil)
		}
	}
	return f.cycles
}

func (f *cycleFinder) dfs(node string, path []string) {
	f.visited[node] = true
	f.inStack[node] = true
	path = append(path, node)

	for _, neighbour := range f.adj[node] {
		if !f.visited[neighbour] {
			f.dfs(neighbour, path)
		} else if f.inStack[neighbour] {
			f.recordCycle(path, neighbour)
		}
	}
	f.inStack[node] = false
}

// recordCycle records the loop segment of path that starts at neighbour.
func (f *cycleFinder) recordCycle(path []string, neighbour string) {
	for i, n := range path {
		if n == neighbour {
			f.cycles = append(f.cycles, strings.Join(append(path[i:], neighbour), " → "))
			return
		}
	}
}

// technologyAllowed enforces that elements of elementKind only use technologies
// from the given allowed list.
func technologyAllowed(c model.Constraint, m *model.BausteinsichtModel) []Violation {
	flat, err := model.FlattenElements(m)
	if err != nil {
		return []Violation{{ConstraintID: c.ID, Message: err.Error()}}
	}
	allowed := make(map[string]bool, len(c.Technologies))
	for _, t := range c.Technologies {
		allowed[strings.ToLower(t)] = true
	}

	sel := elementSelector{tag: c.Tag, kind: c.ElementKind}

	var bad []string
	for id, el := range flat {
		if !sel.matches(id, el) {
			continue
		}
		if el.Technology == "" {
			continue // technology not set — use required-field rule to enforce that separately
		}
		if !allowed[strings.ToLower(el.Technology)] {
			bad = append(bad, fmt.Sprintf("%s: technology %q not in allowed list [%s]",
				id, el.Technology, strings.Join(c.Technologies, ", ")))
		}
	}
	sort.Strings(bad)
	if len(bad) == 0 {
		return nil
	}
	return []Violation{{
		ConstraintID: c.ID,
		Message:      withDescription(c, fmt.Sprintf("%s elements must use one of [%s]", technologySelectorName(sel, c), strings.Join(c.Technologies, ", "))),
		Elements:     bad,
	}}
}

// technologySelectorName names the elements of a technology-allowed
// constraint: the kind as before, or the tag.
func technologySelectorName(sel elementSelector, c model.Constraint) string {
	if sel.tag != "" {
		return sel.describe()
	}
	return c.ElementKind
}

// withDescription puts the constraint's description in front of msg; a
// constraint without one gives just msg (no empty ": " prefix, #689).
func withDescription(c model.Constraint, msg string) string {
	if c.Description == "" {
		return msg
	}
	return c.Description + ": " + msg
}
