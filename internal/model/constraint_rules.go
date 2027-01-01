package model

import "fmt"

const (
	ruleAllowedRelationship = "allowed-relationship"
	ruleMaxDepth            = "max-depth"
	ruleNoRelationship      = "no-relationship"
	ruleRequiredField       = "required-field"
	ruleTechnologyAllowed   = "technology-allowed"
	keyFromKind             = "from-kind"
	keyFromTag              = "from-tag"
	keyToKind               = "to-kind"
	keyToTag                = "to-tag"
	keyFromKinds            = "from-kinds"
	keyFromTags             = "from-tags"
	keyElementKind          = "element-kind"
)

// ConstraintRules lists the rule names a Constraint may use, sorted. It is the
// single source for `validate`, the JSON Schema enum and the lint engine's
// own test, which checks that every name is evaluated (#689).
var ConstraintRules = []string{
	ruleAllowedRelationship,
	ruleMaxDepth,
	"no-circular-dependency",
	"no-outgoing-dependency",
	ruleNoRelationship,
	ruleRequiredField,
	ruleTechnologyAllowed,
}

// IsConstraintRule reports whether rule is one of ConstraintRules.
func IsConstraintRule(rule string) bool {
	for _, r := range ConstraintRules {
		if r == rule {
			return true
		}
	}
	return false
}

// ConstraintProblem is a missing or unusable part of a constraint definition.
type ConstraintProblem struct {
	Field   string // JSON name of the field, "" for the constraint as a whole
	Message string
}

// constraintFields lists, per rule, the JSON names of the fields the
// rule reads; "rule", "id" and "description" are read by every rule. It is the
// base of the "field of another rule" warning (#727).
var constraintFields = map[string][]string{
	ruleNoRelationship:       {"from", keyFromTag, keyFromKind, "to", keyToTag, keyToKind},
	ruleAllowedRelationship:  {"from", keyFromTag, keyFromKind, keyFromTags, keyFromKinds, "to", keyToTag, keyToKind},
	ruleRequiredField:        {keyElementKind, "tag", "field"},
	ruleMaxDepth:             {"max"},
	"no-circular-dependency": {},
	"no-outgoing-dependency": {"from", keyFromTag, keyFromKind, keyFromTags, keyFromKinds},
	ruleTechnologyAllowed:    {keyElementKind, "tag", "technologies"},
}

// CheckConstraint returns what is missing in the definition of c for its rule:
// a constraint without the selectors or values its rule needs matches nothing
// (or everything), so it is reported instead of evaluated (#727). An unknown
// rule is reported elsewhere.
func CheckConstraint(c Constraint) []ConstraintProblem {
	switch c.Rule {
	case ruleNoRelationship, ruleAllowedRelationship:
		return checkRelationshipConstraint(c)
	case ruleRequiredField:
		return checkRequiredFieldConstraint(c)
	case ruleMaxDepth:
		if c.Max < 1 {
			return []ConstraintProblem{{Field: "max", Message: fmt.Sprintf("max must be at least 1, got %d", c.Max)}}
		}
	case ruleTechnologyAllowed:
		return checkTechnologyConstraint(c)
	}
	return nil
}

// checkRelationshipConstraint reports a missing from or to selector.
func checkRelationshipConstraint(c Constraint) []ConstraintProblem {
	var ps []ConstraintProblem
	fromSet := c.From != "" || c.FromTag != "" || c.FromKind != ""
	if c.Rule == ruleAllowedRelationship {
		fromSet = fromSet || len(c.FromTags) > 0 || len(c.FromKinds) > 0
	}
	if !fromSet {
		ps = append(ps, ConstraintProblem{Message: fmt.Sprintf("rule %q needs a from selector (from, from-tag or from-kind)", c.Rule)})
	}
	if c.To == "" && c.ToTag == "" && c.ToKind == "" {
		ps = append(ps, ConstraintProblem{Message: fmt.Sprintf("rule %q needs a to selector (to, to-tag or to-kind)", c.Rule)})
	}
	return ps
}

// checkRequiredFieldConstraint reports a missing selector and a field that the
// rule cannot check.
func checkRequiredFieldConstraint(c Constraint) []ConstraintProblem {
	var ps []ConstraintProblem
	if c.ElementKind == "" && c.Tag == "" {
		ps = append(ps, ConstraintProblem{Message: fmt.Sprintf("rule %q needs an element-kind or tag selector", c.Rule)})
	}
	switch c.Field {
	case "description", "technology", "title":
	default:
		ps = append(ps, ConstraintProblem{Field: "field", Message: fmt.Sprintf("field %q must be one of description, technology, title", c.Field)})
	}
	return ps
}

// checkTechnologyConstraint reports a missing selector and an empty list of
// allowed technologies.
func checkTechnologyConstraint(c Constraint) []ConstraintProblem {
	var ps []ConstraintProblem
	if c.ElementKind == "" && c.Tag == "" {
		ps = append(ps, ConstraintProblem{Message: fmt.Sprintf("rule %q needs an element-kind or tag selector", c.Rule)})
	}
	if len(c.Technologies) == 0 {
		ps = append(ps, ConstraintProblem{Field: "technologies", Message: "technologies must list at least one allowed technology"})
	}
	return ps
}

// UnusedConstraintFields returns the JSON names of the fields that are set on c
// but not read by its rule.
func UnusedConstraintFields(c Constraint) []string {
	used, known := constraintFields[c.Rule]
	if !known {
		return nil
	}
	set := map[string]bool{
		"from": c.From != "", keyFromTag: c.FromTag != "", keyFromKind: c.FromKind != "",
		keyFromTags: len(c.FromTags) > 0, keyFromKinds: len(c.FromKinds) > 0,
		"to": c.To != "", keyToTag: c.ToTag != "", keyToKind: c.ToKind != "",
		keyElementKind: c.ElementKind != "", "tag": c.Tag != "", "field": c.Field != "",
		"max": c.Max != 0, "technologies": len(c.Technologies) > 0,
	}
	for _, f := range used {
		delete(set, f)
	}
	var unused []string
	for _, f := range []string{"from", keyFromTag, keyFromKind, keyFromTags, keyFromKinds, "to", keyToTag, keyToKind, keyElementKind, "tag", "field", "max", "technologies"} {
		if set[f] {
			unused = append(unused, f)
		}
	}
	return unused
}
