package model

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	msgMissingTitle = "missing required field \"title\""
	docLinksSuffix  = ".docLinks"
)

const (
	modelPathPrefix = "model."
	relPathFmt      = "relationships[%d]"
)

// ValidationError describes a single validation problem with its model path.
type ValidationError struct {
	Path    string
	Message string
}

func (e ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Path, e.Message)
}

// ValidationWarning describes a non-fatal issue with the model.
type ValidationWarning struct {
	Path    string
	Message string
}

// ValidationResult holds both errors and warnings from validation.
type ValidationResult struct {
	Errors   []ValidationError
	Warnings []ValidationWarning
}

// Validate checks the model for consistency and returns all found errors.
func Validate(m *BausteinsichtModel) []ValidationError {
	result := ValidateWithWarnings(m)
	return result.Errors
}

// ValidateWithWarnings checks the model for consistency and returns errors and warnings.
func ValidateWithWarnings(m *BausteinsichtModel) ValidationResult {
	var result ValidationResult
	result.Warnings = append(result.Warnings, m.UnknownFields...)
	result.Errors = append(result.Errors, validateElementKinds(m)...)
	result.Errors = append(result.Errors, validateElements(m)...)
	result.Errors = append(result.Errors, validateRelationships(m)...)
	result.Errors = append(result.Errors, validateViews(m)...)
	result.Errors = append(result.Errors, validateDynamicViews(m)...)
	result.Errors = append(result.Errors, validatePatterns(m)...)
	result.Errors = append(result.Errors, validateDuplicateDecisionIDs(m)...)
	result.Errors = append(result.Errors, validateDecisions(m)...)
	decisionErrs, decisionWarns := validateDecisionRecords(m)
	result.Errors = append(result.Errors, decisionErrs...)
	result.Warnings = append(result.Warnings, decisionWarns...)
	result.Errors = append(result.Errors, validateConstraints(m)...)
	result.Errors = append(result.Errors, validateStaleDetection(m)...)
	result.Warnings = append(result.Warnings, validateEmptyModel(m)...)
	result.Warnings = append(result.Warnings, validateDocLinkTypes(m)...)
	result.Warnings = append(result.Warnings, validateUnusedConstraintFields(m)...)
	result.Warnings = append(result.Warnings, validateLifecycleStatus(m)...)
	result.Warnings = append(result.Warnings, validateOrphanDecisions(m)...)
	result.Warnings = append(result.Warnings, validateSupersededDecisions(m)...)
	return result
}

// validateElementKinds checks that an element kind's optional c4 override is a
// known C4 macro name (BR-035, #633).
func validateElementKinds(m *BausteinsichtModel) []ValidationError {
	var errs []ValidationError
	kinds := make([]string, 0, len(m.Specification.Elements))
	for k := range m.Specification.Elements {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		if c4 := m.Specification.Elements[k].C4; c4 != "" && !IsValidC4Macro(c4) {
			errs = append(errs, ValidationError{
				Path:    "specification.elements." + k + ".c4",
				Message: fmt.Sprintf("unknown c4 macro %q (see the specification for the allowed C4 macro names)", c4),
			})
		}
	}
	return errs
}

// validateEmptyModel checks for models with no specification or no elements.
func validateEmptyModel(m *BausteinsichtModel) []ValidationWarning {
	var warnings []ValidationWarning
	if len(m.Specification.Elements) == 0 {
		warnings = append(warnings, ValidationWarning{
			Path:    "specification",
			Message: "no element kinds defined in specification",
		})
	}
	if len(m.Model) == 0 {
		warnings = append(warnings, ValidationWarning{
			Path:    "model",
			Message: "model is empty (no elements defined)",
		})
	}
	return warnings
}

func validateElements(m *BausteinsichtModel) []ValidationError {
	var errs []ValidationError
	for id, elem := range m.Model {
		if err := validateElementID(id); err != nil {
			errs = append(errs, ValidationError{Path: modelPathPrefix + id, Message: err.Error()})
		}
		errs = append(errs, validateElement(m, "model."+id, elem, 1)...)
	}
	return errs
}

func validateElement(m *BausteinsichtModel, path string, elem Element, depth int) []ValidationError {
	var errs []ValidationError

	if depth > MaxElementDepth {
		errs = append(errs, ValidationError{
			Path:    path,
			Message: fmt.Sprintf("element nesting exceeds maximum depth of %d", MaxElementDepth),
		})
		return errs
	}

	if elem.Kind == "" {
		errs = append(errs, ValidationError{Path: path, Message: "missing required field \"kind\""})
	} else {
		kindDef, known := m.Specification.Elements[elem.Kind]
		if !known {
			errs = append(errs, ValidationError{
				Path:    path,
				Message: fmt.Sprintf("unknown kind %q", elem.Kind),
			})
		} else if len(elem.Children) > 0 && !kindDef.Container {
			errs = append(errs, ValidationError{
				Path:    path,
				Message: fmt.Sprintf("kind %q does not allow children (container: false)", elem.Kind),
			})
		}
	}

	if elem.Title == "" {
		errs = append(errs, ValidationError{Path: path, Message: msgMissingTitle})
	}

	errs = append(errs, validateDocLinks(path+docLinksSuffix, elem.DocLinks)...)
	errs = append(errs, validateElementTags(m, path, elem)...)
	errs = append(errs, validateLastModified(path, elem)...)

	for childID, child := range elem.Children {
		if err := validateElementID(childID); err != nil {
			errs = append(errs, ValidationError{Path: path + "." + childID, Message: err.Error()})
		}
		errs = append(errs, validateElement(m, path+"."+childID, child, depth+1)...)
	}

	return errs
}

// validateDocLinks checks that every DocLink entry (on an element or a view,
// #543) has both a type and an href — both are required for the link to be
// renderable as a clickable icon with a meaningful glyph.
func validateDocLinks(path string, links []DocLink) []ValidationError {
	var errs []ValidationError
	for i, dl := range links {
		entryPath := fmt.Sprintf("%s[%d]", path, i)
		if dl.Type == "" {
			errs = append(errs, ValidationError{Path: entryPath, Message: "missing required field \"type\""})
		}
		if dl.Href == "" {
			errs = append(errs, ValidationError{Path: entryPath, Message: "missing required field \"href\""})
		}
	}
	return errs
}

// validCardinalities and validDataFlows as lookup maps avoid repeated linear
// searches inside the hot relationship-validation loop.
var validCardinalities = func() map[string]bool {
	m := make(map[string]bool, len(ValidCardinalities))
	for _, c := range ValidCardinalities {
		m[c] = true
	}
	return m
}()

var validDataFlows = func() map[string]bool {
	m := make(map[string]bool, len(ValidDataFlows))
	for _, df := range ValidDataFlows {
		m[df] = true
	}
	return m
}()

func validateRelationships(m *BausteinsichtModel) []ValidationError {
	var errs []ValidationError
	// Track seen relationships keyed by "from->to->kind->label" to allow
	// multiple relationships between the same pair with different kind or label. (#142)
	type relSig struct {
		from, to, kind, label string
	}
	seen := make(map[relSig]int) // signature → first index

	for i, rel := range m.Relationships {
		path := fmt.Sprintf(relPathFmt, i)

		if _, err := lookupElement(m, rel.From); err != nil {
			errs = append(errs, ValidationError{
				Path:    path,
				Message: fmt.Sprintf("from %q does not resolve to an existing element", rel.From),
			})
		}
		if _, err := lookupElement(m, rel.To); err != nil {
			errs = append(errs, ValidationError{
				Path:    path,
				Message: fmt.Sprintf("to %q does not resolve to an existing element", rel.To),
			})
		}
		if rel.Kind != "" {
			if _, known := m.Specification.Relationships[rel.Kind]; !known {
				errs = append(errs, ValidationError{
					Path:    path,
					Message: fmt.Sprintf("unknown relationship kind %q", rel.Kind),
				})
			}
		}
		if rel.Cardinality != "" && !validCardinalities[rel.Cardinality] {
			errs = append(errs, ValidationError{
				Path:    path,
				Message: fmt.Sprintf("invalid cardinality %q (valid: %v)", rel.Cardinality, ValidCardinalities),
			})
		}
		if rel.DataFlow != "" && !validDataFlows[rel.DataFlow] {
			errs = append(errs, ValidationError{
				Path:    path,
				Message: fmt.Sprintf("invalid dataFlow %q (valid: %v)", rel.DataFlow, ValidDataFlows),
			})
		}

		// Detect fully duplicate relationships (same from, to, kind, and label). (#117, #142)
		// Multiple relationships between the same pair are allowed if they
		// differ in kind or label.
		sig := relSig{from: rel.From, to: rel.To, kind: rel.Kind, label: rel.Label}
		if firstIdx, exists := seen[sig]; exists {
			errs = append(errs, ValidationError{
				Path:    path,
				Message: fmt.Sprintf("duplicate relationship %s → %s (first at relationships[%d])", rel.From, rel.To, firstIdx),
			})
		} else {
			seen[sig] = i
		}
	}
	return errs
}

// validLayouts is the set of allowed values for View.Layout.
var validLayouts = map[string]bool{
	"":        true,
	"layered": true,
	"grid":    true,
	"none":    true,
	"nested":  true,
}

func validateViews(m *BausteinsichtModel) []ValidationError {
	var errs []ValidationError
	validTagIDs := make(map[string]bool)
	for _, tag := range m.Specification.Tags {
		validTagIDs[tag.ID] = true
	}
	for id, view := range m.Views {
		errs = append(errs, validateView(m, "views."+id, view, validTagIDs)...)
	}
	return errs
}

// validateView checks one view: title, layout, doc links, scope, the elements
// of include and exclude, and the tags of its filters.
func validateView(m *BausteinsichtModel, path string, view View, validTagIDs map[string]bool) []ValidationError {
	var errs []ValidationError
	if view.Title == "" {
		errs = append(errs, ValidationError{Path: path, Message: msgMissingTitle})
	}
	if !validLayouts[view.Layout] {
		errs = append(errs, ValidationError{
			Path:    path,
			Message: fmt.Sprintf("invalid layout %q (must be \"layered\", \"grid\", \"none\", \"nested\", or empty)", view.Layout),
		})
	}
	errs = append(errs, validateDocLinks(path+docLinksSuffix, view.DocLinks)...)
	if view.Scope != "" {
		if _, err := lookupElement(m, view.Scope); err != nil {
			errs = append(errs, ValidationError{
				Path:    path,
				Message: fmt.Sprintf("scope %q does not resolve to an existing element", view.Scope),
			})
		}
	}
	if view.Layout == "nested" && view.Scope == "" {
		errs = append(errs, ValidationError{
			Path:    path,
			Message: "layout \"nested\" requires a \"scope\" (it renders the scope's container nesting as concentric containers)",
		})
	}
	errs = append(errs, missingViewElements(m, path+".include", view.Include)...)
	errs = append(errs, missingViewElements(m, path+".exclude", view.Exclude)...)
	errs = append(errs, undefinedViewTags(path+".filter-tags", view.FilterTags, validTagIDs)...)
	errs = append(errs, undefinedViewTags(path+".exclude-tags", view.ExcludeTags, validTagIDs)...)
	return errs
}

// missingViewElements reports the entries of an include or exclude list that do
// not name an existing element (patterns with a wildcard are checked at render time).
func missingViewElements(m *BausteinsichtModel, path string, entries []string) []ValidationError {
	var errs []ValidationError
	for _, entry := range entries {
		if strings.Contains(entry, "*") {
			continue
		}
		if _, err := lookupElement(m, entry); err != nil {
			errs = append(errs, ValidationError{Path: path, Message: fmt.Sprintf("element %q does not exist", entry)})
		}
	}
	return errs
}

// undefinedViewTags reports the tags of a view filter that specification.tags does not define.
func undefinedViewTags(path string, tags []string, validTagIDs map[string]bool) []ValidationError {
	var errs []ValidationError
	for _, tag := range tags {
		if !validTagIDs[tag] {
			errs = append(errs, ValidationError{Path: path, Message: fmt.Sprintf("tag %q is not defined in specification.tags", tag)})
		}
	}
	return errs
}

var validStepTypes = map[StepType]bool{
	StepSync:   true,
	StepAsync:  true,
	StepReturn: true,
	StepAlt:    true,
	StepElse:   true,
	StepOpt:    true,
	StepGroup:  true,
	StepEnd:    true,
	"":         true, // omitted → default sync
}

// isBlockStep reports whether a step frames other steps (alt, else, opt, group,
// end) instead of sending a message. Block steps have no from/to.
func isBlockStep(t StepType) bool {
	switch t {
	case StepAlt, StepElse, StepOpt, StepGroup, StepEnd:
		return true
	}
	return false
}

func validateDynamicViews(m *BausteinsichtModel) []ValidationError {
	var errs []ValidationError
	for vi, dv := range m.DynamicViews {
		errs = append(errs, validateDynamicView(m, dv, fmt.Sprintf("dynamicViews[%d]", vi))...)
	}
	return errs
}

func validateDynamicView(m *BausteinsichtModel, dv DynamicView, path string) []ValidationError {
	var errs []ValidationError
	if dv.Key == "" {
		errs = append(errs, ValidationError{Path: path, Message: "missing required field \"key\""})
	}
	if dv.Title == "" {
		errs = append(errs, ValidationError{Path: path, Message: msgMissingTitle})
	}
	if len(dv.Steps) == 0 {
		return append(errs, ValidationError{Path: path, Message: "dynamic view must have at least one step"})
	}
	seenIndex := make(map[int]bool)
	for si, step := range dv.Steps {
		spath := fmt.Sprintf("%s.steps[%d]", path, si)
		errs = append(errs, validateStep(m, step, spath)...)
		if seenIndex[step.Index] {
			errs = append(errs, ValidationError{
				Path:    spath,
				Message: fmt.Sprintf("duplicate step index %d", step.Index),
			})
		}
		seenIndex[step.Index] = true
	}
	return append(errs, validateStepBlocks(dv.Steps, path)...)
}

// validateStep checks one step: its type and, for message steps, that from and
// to resolve to elements.
func validateStep(m *BausteinsichtModel, step SequenceStep, spath string) []ValidationError {
	var errs []ValidationError
	if !validStepTypes[step.Type] {
		return append(errs, ValidationError{
			Path:    spath,
			Message: fmt.Sprintf("invalid type %q (must be \"sync\", \"async\", \"return\", or a block: \"alt\", \"else\", \"opt\", \"group\", \"end\")", step.Type),
		})
	}
	if isBlockStep(step.Type) {
		return errs
	}
	if _, err := lookupElement(m, step.From); err != nil {
		errs = append(errs, ValidationError{
			Path:    spath,
			Message: fmt.Sprintf("from %q does not resolve to an existing element", step.From),
		})
	}
	if _, err := lookupElement(m, step.To); err != nil {
		errs = append(errs, ValidationError{
			Path:    spath,
			Message: fmt.Sprintf("to %q does not resolve to an existing element", step.To),
		})
	}
	return errs
}

// validateStepBlocks checks, in step-index order, that every alt/opt/group is
// closed by an end, that every end closes a block, and that else sits directly
// inside an alt.
func validateStepBlocks(steps []SequenceStep, path string) []ValidationError {
	ordered := make([]SequenceStep, len(steps))
	copy(ordered, steps)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Index < ordered[j].Index })

	var errs []ValidationError
	var open []SequenceStep
	for _, step := range ordered {
		switch step.Type {
		case StepAlt, StepOpt, StepGroup:
			open = append(open, step)
		case StepElse:
			if len(open) == 0 || open[len(open)-1].Type != StepAlt {
				errs = append(errs, ValidationError{
					Path:    path,
					Message: fmt.Sprintf("step index %d: \"else\" is only allowed directly inside an \"alt\"", step.Index),
				})
			}
		case StepEnd:
			if len(open) == 0 {
				errs = append(errs, ValidationError{
					Path:    path,
					Message: fmt.Sprintf("step index %d: \"end\" without an open block", step.Index),
				})
				continue
			}
			open = open[:len(open)-1]
		}
	}
	for _, step := range open {
		errs = append(errs, ValidationError{
			Path:    path,
			Message: fmt.Sprintf("\"%s\" opened at step index %d is never closed (add an \"end\" step)", step.Type, step.Index),
		})
	}
	return errs
}

// validateElementID checks that an element ID is valid.
func validateElementID(id string) error {
	if strings.TrimSpace(id) == "" {
		return fmt.Errorf("invalid element ID %q: must not be empty or whitespace", id)
	}
	return nil
}

// lookupElement resolves a dot-notation path to an Element within the model.
func lookupElement(m *BausteinsichtModel, path string) (Element, error) {
	head, rest, hasDot := strings.Cut(path, ".")
	elem, ok := m.Model[head]
	if !ok {
		return Element{}, fmt.Errorf("element %q not found", head)
	}
	if !hasDot {
		return elem, nil
	}
	return lookupChild(elem, rest)
}

func lookupChild(parent Element, path string) (Element, error) {
	head, rest, hasDot := strings.Cut(path, ".")
	child, ok := parent.Children[head]
	if !ok {
		return Element{}, fmt.Errorf("element %q not found", head)
	}
	if !hasDot {
		return child, nil
	}
	return lookupChild(child, rest)
}

// validateLifecycleStatus checks element status fields for validity and lifecycle warnings.
func validateLifecycleStatus(m *BausteinsichtModel) []ValidationWarning {
	var warnings []ValidationWarning
	flatElements, _ := FlattenElements(m)

	// Collect outgoing relationships by element
	outgoing := make(map[string][]string)
	for _, rel := range m.Relationships {
		outgoing[rel.From] = append(outgoing[rel.From], rel.To)
	}

	for id, elem := range flatElements {
		if elem.Status == "" {
			continue // Status is optional
		}
		path := modelPathPrefix + id

		// Validate status value
		if !slices.Contains(ValidStatuses, elem.Status) {
			warnings = append(warnings, ValidationWarning{
				Path:    path,
				Message: fmt.Sprintf("unknown status %q; valid values are: %v", elem.Status, ValidStatuses),
			})
			continue
		}

		// Rule: archived elements should not have outgoing relationships
		if elem.Status == StatusArchived && len(outgoing[id]) > 0 {
			warnings = append(warnings, ValidationWarning{
				Path:    path,
				Message: fmt.Sprintf("archived element has %d outgoing relationships; archived elements should not have active relationships", len(outgoing[id])),
			})
		}

		// Rule: deprecated elements should ideally have a successor
		if elem.Status == StatusDeprecated && !hasDeployedSuccessor(elem, outgoing[id], flatElements) {
			warnings = append(warnings, ValidationWarning{
				Path:    path,
				Message: "deprecated element has no deployed successor of the same kind; consider linking to a replacement",
			})
		}
	}

	return warnings
}

// hasDeployedSuccessor reports whether one of the targets of a deprecated
// element is a deployed element of the same kind.
func hasDeployedSuccessor(elem *Element, targets []string, flatElements map[string]*Element) bool {
	for _, target := range targets {
		if targetElem, ok := flatElements[target]; ok && targetElem.Status == StatusDeployed && targetElem.Kind == elem.Kind {
			return true
		}
	}
	return false
}

// validatePatterns checks pattern definitions for consistency
func validatePatterns(m *BausteinsichtModel) []ValidationError {
	var errs []ValidationError
	for patternID, pattern := range m.Specification.Patterns {
		path := "specification.patterns." + patternID
		errs = append(errs, validatePatternElements(m, path, pattern)...)
		errs = append(errs, validatePatternRelationships(m, path, pattern)...)
	}
	return errs
}

// validatePatternElements checks that every element of a pattern has a kind and that
// the kind is defined in the specification.
func validatePatternElements(m *BausteinsichtModel, path string, pattern PatternDefinition) []ValidationError {
	var errs []ValidationError
	for i, elem := range pattern.Elements {
		elemPath := fmt.Sprintf("%s.elements[%d]", path, i)
		if elem.Kind == "" {
			errs = append(errs, ValidationError{Path: elemPath, Message: "missing required field \"kind\""})
		} else if _, exists := m.Specification.Elements[elem.Kind]; !exists {
			errs = append(errs, ValidationError{Path: elemPath, Message: fmt.Sprintf("unknown kind %q", elem.Kind)})
		}
	}
	return errs
}

// validatePatternRelationships checks that the relationship kinds of a pattern exist.
func validatePatternRelationships(m *BausteinsichtModel, path string, pattern PatternDefinition) []ValidationError {
	var errs []ValidationError
	for i, rel := range pattern.Relationships {
		if rel.Kind == "" {
			continue
		}
		if _, exists := m.Specification.Relationships[rel.Kind]; !exists {
			errs = append(errs, ValidationError{
				Path:    fmt.Sprintf("%s.relationships[%d]", path, i),
				Message: fmt.Sprintf("unknown relationship kind %q", rel.Kind),
			})
		}
	}
	return errs
}

// validateDuplicateDecisionIDs checks that no two entries in specification.decisions
// share the same id. A silent collision would make knownDecisions (below) and
// decisionMap (internal/sync/badge.go) pick whichever entry happens to be last,
// so linked elements/relationships could display the wrong decision's title/status
// with no indication anything is wrong.
func validateDuplicateDecisionIDs(m *BausteinsichtModel) []ValidationError {
	var errs []ValidationError

	seen := make(map[string]bool)
	for _, decision := range m.Specification.Decisions {
		if seen[decision.ID] {
			errs = append(errs, ValidationError{
				Path:    "specification.decisions",
				Message: fmt.Sprintf("duplicate decision id %q", decision.ID),
			})
			continue
		}
		seen[decision.ID] = true
	}

	return errs
}

// validateDecisions checks for unknown ADR IDs referenced by elements and relationships.
func validateDecisions(m *BausteinsichtModel) []ValidationError {
	var errs []ValidationError

	// Build a map of known decision IDs
	knownDecisions := make(map[string]bool)
	for _, decision := range m.Specification.Decisions {
		knownDecisions[decision.ID] = true
	}

	// Check elements
	flatElements, _ := FlattenElements(m)
	for id, elem := range flatElements {
		for _, decisionID := range elem.Decisions {
			if !knownDecisions[decisionID] {
				errs = append(errs, ValidationError{
					Path:    modelPathPrefix + id,
					Message: fmt.Sprintf("references unknown decision %q", decisionID),
				})
			}
		}
	}

	// Check relationships
	for i, rel := range m.Relationships {
		for _, decisionID := range rel.Decisions {
			if !knownDecisions[decisionID] {
				errs = append(errs, ValidationError{
					Path:    fmt.Sprintf(relPathFmt, i),
					Message: fmt.Sprintf("references unknown decision %q", decisionID),
				})
			}
		}
	}

	return errs
}

// validateOrphanDecisions checks for decisions that are not referenced by any element or relationship.
func validateOrphanDecisions(m *BausteinsichtModel) []ValidationWarning {
	var warnings []ValidationWarning

	// Build a set of referenced decisions
	referencedDecisions := make(map[string]bool)

	flatElements, _ := FlattenElements(m)
	for _, elem := range flatElements {
		for _, decisionID := range elem.Decisions {
			referencedDecisions[decisionID] = true
		}
	}

	for _, rel := range m.Relationships {
		for _, decisionID := range rel.Decisions {
			referencedDecisions[decisionID] = true
		}
	}

	// Check for orphans
	for _, decision := range m.Specification.Decisions {
		if !referencedDecisions[decision.ID] {
			warnings = append(warnings, ValidationWarning{
				Path:    "specification.decisions",
				Message: fmt.Sprintf("decision %q is not referenced by any element or relationship", decision.ID),
			})
		}
	}

	return warnings
}

// validateSupersededDecisions checks for superseded decisions that are still referenced.
func validateSupersededDecisions(m *BausteinsichtModel) []ValidationWarning {
	var warnings []ValidationWarning

	// Build a map of decision status
	decisionStatus := make(map[string]ADRStatus)
	for _, decision := range m.Specification.Decisions {
		decisionStatus[decision.ID] = decision.Status
	}

	// Check elements
	flatElements, _ := FlattenElements(m)
	for id, elem := range flatElements {
		for _, decisionID := range elem.Decisions {
			if status, exists := decisionStatus[decisionID]; exists && status == ADRSuperseded {
				warnings = append(warnings, ValidationWarning{
					Path:    modelPathPrefix + id,
					Message: fmt.Sprintf("references superseded decision %q", decisionID),
				})
			}
		}
	}

	// Check relationships
	for i, rel := range m.Relationships {
		for _, decisionID := range rel.Decisions {
			if status, exists := decisionStatus[decisionID]; exists && status == ADRSuperseded {
				warnings = append(warnings, ValidationWarning{
					Path:    fmt.Sprintf(relPathFmt, i),
					Message: fmt.Sprintf("references superseded decision %q", decisionID),
				})
			}
		}
	}

	return warnings
}

// validateConstraints checks that every constraint names a known rule and that
// constraint IDs are unique (BR-036, BR-037, #689). Without it `validate` said
// "Model is valid." and only `lint` failed.
func validateConstraints(m *BausteinsichtModel) []ValidationError {
	var errs []ValidationError
	seen := make(map[string]bool)
	for i, c := range m.Constraints {
		errs = append(errs, validateConstraintRule(i, c)...)
		if c.ID == "" {
			continue
		}
		if seen[c.ID] {
			errs = append(errs, ValidationError{
				Path:    fmt.Sprintf("constraints[%d].id", i),
				Message: fmt.Sprintf("duplicate constraint id %q", c.ID),
			})
		}
		seen[c.ID] = true
	}
	return errs
}

// validateConstraintRule reports an unknown rule, or what a known rule lacks.
func validateConstraintRule(i int, c Constraint) []ValidationError {
	if !IsConstraintRule(c.Rule) {
		return []ValidationError{{
			Path:    fmt.Sprintf("constraints[%d].rule", i),
			Message: fmt.Sprintf("unknown constraint rule %q (valid: %s)", c.Rule, strings.Join(ConstraintRules, ", ")),
		}}
	}
	var errs []ValidationError
	for _, p := range CheckConstraint(c) {
		path := fmt.Sprintf("constraints[%d]", i)
		if p.Field != "" {
			path += "." + p.Field
		}
		errs = append(errs, ValidationError{Path: path, Message: p.Message})
	}
	return errs
}

// validateElementTags checks that every tag of an element is defined in
// specification.tags, like the filter-tags of views (BR-017, BR-039, #726).
func validateElementTags(m *BausteinsichtModel, path string, elem Element) []ValidationError {
	var errs []ValidationError
	defined := make(map[string]bool, len(m.Specification.Tags))
	for _, tag := range m.Specification.Tags {
		defined[tag.ID] = true
	}
	for _, tag := range elem.Tags {
		if !defined[tag] {
			errs = append(errs, ValidationError{
				Path:    path + ".tags",
				Message: fmt.Sprintf("tag %q is not defined in specification.tags", tag),
			})
		}
	}
	return errs
}

// validateLastModified checks that lastModified, which overrides the
// git-based staleness date, is an RFC3339 timestamp; stale detection ignores
// any other text silently (BR-040, #726).
func validateLastModified(path string, elem Element) []ValidationError {
	if elem.LastModified == "" {
		return nil
	}
	if _, err := time.Parse(time.RFC3339, elem.LastModified); err != nil {
		return []ValidationError{{
			Path:    path + ".lastModified",
			Message: fmt.Sprintf("lastModified %q is not an RFC3339 timestamp (for example \"2020-01-01T00:00:00Z\")", elem.LastModified),
		}}
	}
	return nil
}

// validateStaleDetection checks meta.staleDetection.thresholdDays: a
// non-negative whole number (BR-041, #726).
func validateStaleDetection(m *BausteinsichtModel) []ValidationError {
	cfg, ok := m.Meta["staleDetection"].(map[string]interface{})
	if !ok {
		return nil
	}
	raw, ok := cfg["thresholdDays"]
	if !ok {
		return nil
	}
	if f, isNum := raw.(float64); isNum && f >= 0 && f == math.Trunc(f) {
		return nil
	}
	return []ValidationError{{
		Path:    "meta.staleDetection.thresholdDays",
		Message: fmt.Sprintf("thresholdDays must be a non-negative integer, got %v", raw),
	}}
}

// ConventionalDocLinkTypes are the docLinks types the tool knows; any other
// value still renders (a generic link icon), so it only warrants a warning.
var ConventionalDocLinkTypes = []string{"arc42", "adr", "persona", "prd", "spec"}

// validateDocLinkTypes warns about docLinks types outside the conventional ones,
// on elements and on views (BR-042, #726).
func validateDocLinkTypes(m *BausteinsichtModel) []ValidationWarning {
	var ws []ValidationWarning
	check := func(path string, links []DocLink) {
		for i, dl := range links {
			if dl.Type == "" || slices.Contains(ConventionalDocLinkTypes, dl.Type) {
				continue
			}
			ws = append(ws, ValidationWarning{
				Path: fmt.Sprintf("%s[%d].type", path, i),
				Message: fmt.Sprintf("unknown docLinks type %q (conventional: %s); it is rendered as a generic link",
					dl.Type, strings.Join(ConventionalDocLinkTypes, ", ")),
			})
		}
	}
	var walk func(path string, elems map[string]Element)
	walk = func(path string, elems map[string]Element) {
		ids := make([]string, 0, len(elems))
		for id := range elems {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			p := path + "." + id
			check(p+docLinksSuffix, elems[id].DocLinks)
			walk(p, elems[id].Children)
		}
	}
	walk("model", m.Model)
	viewKeys := make([]string, 0, len(m.Views))
	for k := range m.Views {
		viewKeys = append(viewKeys, k)
	}
	sort.Strings(viewKeys)
	for _, k := range viewKeys {
		check("views."+k+docLinksSuffix, m.Views[k].DocLinks)
	}
	return ws
}

// validateUnusedConstraintFields warns about constraint fields the rule does
// not read: they have no effect (#727).
func validateUnusedConstraintFields(m *BausteinsichtModel) []ValidationWarning {
	var ws []ValidationWarning
	for i, c := range m.Constraints {
		for _, f := range UnusedConstraintFields(c) {
			ws = append(ws, ValidationWarning{
				Path:    fmt.Sprintf("constraints[%d].%s", i, f),
				Message: fmt.Sprintf("field %q is not used by rule %q and has no effect", f, c.Rule),
			})
		}
	}
	return ws
}
