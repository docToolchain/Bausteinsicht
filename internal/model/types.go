package model

import "slices"

// Element lifecycle status values
const (
	StatusProposed     = "proposed"
	StatusDesign       = "design"
	StatusImplementing = "implementation"
	StatusDeployed     = "deployed"
	StatusDeprecated   = "deprecated"
	StatusArchived     = "archived"
)

var ValidStatuses = []string{
	StatusProposed,
	StatusDesign,
	StatusImplementing,
	StatusDeployed,
	StatusDeprecated,
	StatusArchived,
}

// StatusColor returns the draw.io badge color for a given status
func StatusColor(status string) string {
	switch status {
	case StatusProposed:
		return "#fff2cc" // yellow
	case StatusDesign:
		return "#dae8fc" // blue
	case StatusImplementing:
		return "#ffe6cc" // orange
	case StatusDeployed:
		return "#d5e8d4" // green
	case StatusDeprecated:
		return "#f8cecc" // red
	case StatusArchived:
		return "#f5f5f5" // grey
	default:
		return "#ffffff" // white
	}
}

// DecisionBadgeColor returns the draw.io badge color for a given ADR status
func DecisionBadgeColor(status ADRStatus) string {
	switch status {
	case ADRActive, ADRAccepted:
		return "#0066cc" // blue
	case ADRSuperseded, ADRDeprecated:
		return "#999999" // grey
	case ADRProposed:
		return "#ffcc00" // yellow
	default:
		return "#ffffff" // white
	}
}

// Relationship cardinality values
const (
	CardinalityOneToOne   = "1:1"
	CardinalityOneToMany  = "1:N"
	CardinalityManyToMany = "N:N"
)

var ValidCardinalities = []string{
	CardinalityOneToOne,
	CardinalityOneToMany,
	CardinalityManyToMany,
}

// Data flow annotation values
const (
	DataFlowSync             = "sync"
	DataFlowAsync            = "async"
	DataFlowRequestResponse  = "request/response"
	DataFlowPublishSubscribe = "publish/subscribe"
)

var ValidDataFlows = []string{
	DataFlowSync,
	DataFlowAsync,
	DataFlowRequestResponse,
	DataFlowPublishSubscribe,
}

// Config holds top-level configuration for diagram generation.
type Config struct {
	Metadata *bool  `json:"metadata,omitempty"`
	Legend   *bool  `json:"legend,omitempty"`
	Author   string `json:"author,omitempty"`
	Repo     string `json:"repo,omitempty"`
}

// ModelSnapshot represents a snapshot of architecture (as-is or to-be)
type ModelSnapshot struct {
	Elements      map[string]Element `json:"elements"`
	Relationships []Relationship     `json:"relationships"`
}

// BausteinsichtModel is the top-level model file
type BausteinsichtModel struct {
	Schema        string                 `json:"$schema,omitempty"`
	Config        Config                 `json:"config,omitempty"`
	Meta          map[string]interface{} `json:"meta,omitempty"` // Project metadata (staleDetection config, etc.)
	Specification Specification          `json:"specification"`
	Model         map[string]Element     `json:"model"`
	Relationships []Relationship         `json:"relationships"`
	Views         map[string]View        `json:"views"`
	DynamicViews  []DynamicView          `json:"dynamicViews,omitempty"`
	Constraints   []Constraint           `json:"constraints,omitempty"`
	AsIs          *ModelSnapshot         `json:"asIs,omitempty"`
	ToBe          *ModelSnapshot         `json:"toBe,omitempty"`

	// ElementOrder stores the definition order of element kinds from
	// specification.elements. Used by the layout engine for layer assignment.
	ElementOrder []string `json:"-"`

	// UnknownFields are the warnings about keys of the file that no field
	// knows, found when the file was parsed (#725); validate reports them.
	UnknownFields []ValidationWarning `json:"-"`

	// BaseDir is the directory of the file the model was loaded from, so that
	// paths in the model (decision files, #707) can be checked; empty for a model
	// that was parsed from text.
	BaseDir string `json:"-"`
}

// StepType describes how a sequence step arrow is rendered.
type StepType string

const (
	StepSync   StepType = "sync"
	StepAsync  StepType = "async"
	StepReturn StepType = "return"

	// Block steps open (alt, opt, group), continue (else) or close (end) a
	// frame around the steps between them. They carry only a label.
	StepAlt   StepType = "alt"
	StepElse  StepType = "else"
	StepOpt   StepType = "opt"
	StepGroup StepType = "group"
	StepEnd   StepType = "end"
)

// SequenceStep is one message/call in a dynamic view.
type SequenceStep struct {
	Index int      `json:"index"`
	From  string   `json:"from"`
	To    string   `json:"to"`
	Label string   `json:"label"`
	Type  StepType `json:"type,omitempty"`
}

// DynamicView describes a sequence of interactions between elements.
type DynamicView struct {
	Key         string         `json:"key"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Steps       []SequenceStep `json:"steps"`
}

// Constraint defines an architectural rule that can be enforced via `bausteinsicht lint`.
//
// no-relationship / allowed-relationship endpoint selectors: each side ("from"/"to")
// can be targeted by exact element ID, by tag, or by kind (#542). When more than one
// selector is set for the same side, the most specific one wins: exact ID > tag > kind.
// The allow-list forms (FromTags/FromKinds) rank with their singular counterpart:
// tag/FromTags outrank kind/FromKinds, but not the exact-ID selector.
type Constraint struct {
	ID          string `json:"id"`
	Description string `json:"description"`
	Rule        string `json:"rule"`

	// no-relationship / allowed-relationship: "from" endpoint selector.
	From      string   `json:"from,omitempty"`
	FromTag   string   `json:"from-tag,omitempty"`
	FromKind  string   `json:"from-kind,omitempty"`
	FromTags  []string `json:"from-tags,omitempty"`
	FromKinds []string `json:"from-kinds,omitempty"`

	// no-relationship / allowed-relationship: "to" endpoint selector.
	To     string `json:"to,omitempty"`
	ToTag  string `json:"to-tag,omitempty"`
	ToKind string `json:"to-kind,omitempty"`

	// required-field: element selector — Tag takes precedence over ElementKind if both are set.
	ElementKind string `json:"element-kind,omitempty"`
	Tag         string `json:"tag,omitempty"`
	Field       string `json:"field,omitempty"`

	// max-depth
	Max int `json:"max,omitempty"`

	// technology-allowed
	Technologies []string `json:"technologies,omitempty"`
}

// TagDefinition describes a tag with optional styling for draw.io rendering.
type TagDefinition struct {
	ID          string                 `json:"id"`
	Description string                 `json:"description,omitempty"`
	Style       map[string]interface{} `json:"style,omitempty"`
}

// PatternElement describes an element template in a pattern
type PatternElement struct {
	ID          string           `json:"id"`
	Kind        string           `json:"kind"`
	Title       string           `json:"title"`
	Technology  string           `json:"technology,omitempty"`
	Description string           `json:"description,omitempty"`
	Tags        []string         `json:"tags,omitempty"`
	Children    []PatternElement `json:"children,omitempty"`
}

// PatternRelationship describes a relationship template in a pattern
type PatternRelationship struct {
	ID          string `json:"id"`
	From        string `json:"from"`
	To          string `json:"to"`
	Label       string `json:"label,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Description string `json:"description,omitempty"`
}

// PatternDefinition describes a reusable topology pattern
type PatternDefinition struct {
	Description   string                `json:"description,omitempty"`
	Elements      []PatternElement      `json:"elements"`
	Relationships []PatternRelationship `json:"relationships,omitempty"`
}

// ADRStatus describes the status of an architecture decision record
type ADRStatus string

const (
	ADRProposed   ADRStatus = "proposed"
	ADRAccepted   ADRStatus = "accepted"
	ADRActive     ADRStatus = "active"
	ADRDeprecated ADRStatus = "deprecated"
	ADRSuperseded ADRStatus = "superseded"
)

// KnownADRStatuses are the statuses of a decision that the tools know; validate
// reports any other (#707) and the JSON Schema lists them as an enum.
var KnownADRStatuses = []ADRStatus{ADRProposed, ADRAccepted, ADRActive, ADRDeprecated, ADRSuperseded}

// DecisionRecord represents an architecture decision record (ADR)
type DecisionRecord struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Status   ADRStatus `json:"status"`
	Date     string    `json:"date,omitempty"`
	FilePath string    `json:"file,omitempty"`
}

type Specification struct {
	Elements      map[string]ElementKind       `json:"elements"`
	Relationships map[string]RelationshipKind  `json:"relationships,omitempty"`
	Tags          []TagDefinition              `json:"tags,omitempty"`
	Patterns      map[string]PatternDefinition `json:"patterns,omitempty"`
	Decisions     []DecisionRecord             `json:"decisions,omitempty"`
}

// ElementKind defines an element kind in the specification. C4 optionally
// overrides the C4 macro that export-diagram uses for elements of this kind (#633).
type ElementKind struct {
	Notation    string `json:"notation"`
	Description string `json:"description,omitempty"`
	Container   bool   `json:"container,omitempty"`
	C4          string `json:"c4,omitempty"`
}

// C4Macros lists the C4 macro names accepted for ElementKind.C4 (BR-035). The
// generated schema uses the same list, so the IDE and `validate` cannot drift
// apart (#646).
var C4Macros = []string{
	"Person", "Person_Ext",
	"System", "System_Ext", "SystemDb", "SystemDb_Ext", "SystemQueue", "SystemQueue_Ext",
	"Container", "Container_Ext", "ContainerDb", "ContainerDb_Ext", "ContainerQueue", "ContainerQueue_Ext",
	"Component", "Component_Ext", "ComponentDb", "ComponentDb_Ext", "ComponentQueue", "ComponentQueue_Ext",
}

// IsValidC4Macro reports whether name is a C4 macro accepted for ElementKind.C4.
func IsValidC4Macro(name string) bool {
	return slices.Contains(C4Macros, name)
}

type RelationshipKind struct {
	Notation string `json:"notation"`
	Dashed   bool   `json:"dashed,omitempty"`
}

// IsDashed reports whether the given relationship kind is defined in the
// specification with Dashed: true. An empty or unknown kind is never dashed.
func (s *Specification) IsDashed(kind string) bool {
	if s == nil || kind == "" {
		return false
	}
	return s.Relationships[kind].Dashed
}

type Element struct {
	Kind         string                 `json:"kind"`
	Title        string                 `json:"title"`
	Description  string                 `json:"description,omitempty"`
	Technology   string                 `json:"technology,omitempty"`
	Tags         []string               `json:"tags,omitempty"`
	Status       string                 `json:"status,omitempty"`       // e.g., "deployed", "deprecated", "archived"
	Decisions    []string               `json:"decisions,omitempty"`    // ADR IDs linked to this element
	LastModified string                 `json:"lastModified,omitempty"` // RFC3339 timestamp (optional override for git-based staleness detection)
	Children     map[string]Element     `json:"children,omitempty"`
	Metadata     map[string]string      `json:"metadata,omitempty"`
	Link         string                 `json:"link,omitempty"`        // hyperlink on the draw.io shape and in SVG export
	DocLinks     []DocLink              `json:"docLinks,omitempty"`    // typed documentation links, rendered as clickable icons (#543)
	CodeMapping  map[string]CodeMapping `json:"codeMapping,omitempty"` // element → real code locations, keyed per code-governance backend (#562)
}

// CodeMapping anchors a model element to real code for one code-governance
// backend (e.g. "java" for ArchUnit). Keyed per backend on Element.CodeMapping
// rather than as a flat list so a polyglot model doesn't collide across
// languages — a Go element and its .NET bindings each get their own entry
// (see #562 R5, #572 R6).
type CodeMapping struct {
	// Packages are backend-native package/namespace/module prefixes that
	// belong to this element, prefix-matched the way ArchUnit's package
	// matcher works (e.g. "com.acme.backend.api..").
	Packages []string `json:"packages,omitempty"`
}

// DocLink is a typed link from a diagram element or view to an external
// documentation artifact (arc42 chapter, ADR, PRD/persona, spec, ...),
// rendered as a clickable icon in HTML/SVG export (#543). Type is a free
// string (not a closed enum) so new documentation kinds don't require a
// schema change; conventional values are "arc42", "adr", "persona", "prd",
// "spec". Type "persona" pairs naturally with elements of kind "actor"/"person".
type DocLink struct {
	Type  string `json:"type"`
	Href  string `json:"href"`
	Title string `json:"title,omitempty"`
}

type Relationship struct {
	From        string   `json:"from"`
	To          string   `json:"to"`
	Label       string   `json:"label,omitempty"`
	Technology  string   `json:"technology,omitempty"` // protocol or technology shown on the arrow, e.g. "HTTPS/JSON" (#642)
	Kind        string   `json:"kind,omitempty"`
	Description string   `json:"description,omitempty"`
	Decisions   []string `json:"decisions,omitempty"`
	Cardinality string   `json:"cardinality,omitempty"`
	DataFlow    string   `json:"dataFlow,omitempty"`
}

type View struct {
	Title       string    `json:"title"`
	Scope       string    `json:"scope,omitempty"`
	Include     []string  `json:"include,omitempty"`
	Exclude     []string  `json:"exclude,omitempty"`
	FilterTags  []string  `json:"filter-tags,omitempty"`  // Include only elements with ALL of these tags
	ExcludeTags []string  `json:"exclude-tags,omitempty"` // Exclude elements with ANY of these tags
	Description string    `json:"description,omitempty"`
	Layout      string    `json:"layout,omitempty"`
	Legend      *bool     `json:"legend,omitempty"`   // C4 PlantUML legend; shown unless false (#642)
	DocLinks    []DocLink `json:"docLinks,omitempty"` // view-level documentation links, rendered as a clickable icon row on the page (#543)
}
