package sync

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/beevik/etree"
	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

const (
	newElementMarker = "strokeColor=#FF0000;dashed=1;"
	elementGap       = 40.0
	defaultWidth     = 120.0
	defaultHeight    = 60.0

	// Child element placement within a scope boundary (#330).
	childGridCols = 3
	childStartX   = 20.0
	childStartY   = 80.0
	childSpacingX = 160.0
	childSpacingY = 100.0
)

// applyTagStyles applies styles defined in tag definitions to an element's style.
// For each tag on the element, looks up the corresponding TagDefinition and merges
// any styles defined there into the element's style string.
func applyTagStyles(elem *model.Element, spec *model.Specification, baseStyle string) string {
	if len(elem.Tags) == 0 {
		return baseStyle
	}

	// Build a map of tag ID to TagDefinition for quick lookup
	tagDefMap := make(map[string]model.TagDefinition)
	for _, tagDef := range spec.Tags {
		tagDefMap[tagDef.ID] = tagDef
	}

	// Collect all style properties from tags that apply to this element
	styleProps := make(map[string]interface{})
	for _, tagID := range elem.Tags {
		if tagDef, ok := tagDefMap[tagID]; ok && len(tagDef.Style) > 0 {
			for k, v := range tagDef.Style {
				styleProps[k] = v
			}
		}
	}

	// If no tag styles found, return base style
	if len(styleProps) == 0 {
		return baseStyle
	}

	// Convert style properties to a string and merge with baseStyle
	tagStyleStr := ""
	for k, v := range styleProps {
		tagStyleStr += k + "=" + toString(v) + ";"
	}

	return mergeStyles(baseStyle, tagStyleStr)
}

// toString converts a value to a string representation suitable for draw.io style attributes.
func toString(v interface{}) string {
	switch val := v.(type) {
	case string:
		return val
	case float64:
		if val == float64(int64(val)) {
			return strconv.FormatInt(int64(val), 10)
		}
		return strconv.FormatFloat(val, 'f', -1, 64)
	case int:
		return strconv.Itoa(val)
	case bool:
		return strconv.FormatBool(val)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// ForwardOptions holds optional parameters for forward sync.
type ForwardOptions struct {
	ModelPath string // path to the model file, shown in metadata box
	SyncTime  string // timestamp string, shown in metadata box
	Relayout  bool   // when true, clear and re-layout all view pages
}

// ForwardResult summarises the changes applied to a draw.io document.
type ForwardResult struct {
	ElementsCreated   int
	ElementsUpdated   int
	ElementsDeleted   int
	ConnectorsCreated int
	ConnectorsUpdated int
	ConnectorsDeleted int
	MetadataUpdated   int // metadata and legend boxes created/updated
	Warnings          []string

	// unstyled collects, per kind without a template style, the elements drawn
	// with the default rectangle; reportUnstyledKinds turns it into one warning
	// per kind (#694).
	unstyled map[string]map[string]bool
}

// noteUnstyled records that the element id of kind is drawn without a template style.
func (r *ForwardResult) noteUnstyled(kind, id string) {
	if r.unstyled == nil {
		r.unstyled = make(map[string]map[string]bool)
	}
	if r.unstyled[kind] == nil {
		r.unstyled[kind] = make(map[string]bool)
	}
	r.unstyled[kind][id] = true
}

// reportUnstyledKinds appends one warning per kind without a template style, with
// the number of elements and what to do about it.
func (r *ForwardResult) reportUnstyledKinds() {
	kinds := make([]string, 0, len(r.unstyled))
	for kind := range r.unstyled {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	for _, kind := range kinds {
		n := len(r.unstyled[kind])
		noun := "elements"
		if n == 1 {
			noun = "element"
		}
		r.Warnings = append(r.Warnings, fmt.Sprintf(
			"no template style for kind: %s (%d %s drawn as a plain rectangle): run 'bausteinsicht generate-template' and pass the file with --template",
			kind, n, noun))
	}
	r.unstyled = nil
}

// forwardRenderInputs bundles the read-only inputs threaded through the
// forward-sync render pipeline below: the change set being built, the
// target document/page, style templates, the flattened/full model, and the
// result accumulator. Most S107 "too many parameters" findings in this file
// were the same 4-6 of these values being passed individually through a
// dozen-plus functions; page is unset (nil) above the point where a
// specific view's page has been resolved.
type forwardRenderInputs struct {
	cs        *ChangeSet
	doc       *drawio.Document
	page      *drawio.Page
	templates *drawio.TemplateSet
	flat      map[string]*model.Element
	model     *model.BausteinsichtModel
	result    *ForwardResult
}

// ApplyForward applies ModelElementChanges and ModelRelationshipChanges from cs
// to doc, using templates for styles and m for element data.
// When the model defines views, elements and relationships are placed on their
// corresponding view pages. Without views, falls back to the first page.
// opts is optional — pass nil to skip metadata/legend generation.
func ApplyForward(
	cs *ChangeSet,
	doc *drawio.Document,
	templates *drawio.TemplateSet,
	m *model.BausteinsichtModel,
	opts ...ForwardOptions,
) *ForwardResult {
	result := &ForwardResult{}
	flat, _ := model.FlattenElements(m)

	var fwdOpts ForwardOptions
	if len(opts) > 0 {
		fwdOpts = opts[0]
	}

	in := forwardRenderInputs{cs: cs, doc: doc, templates: templates, flat: flat, model: m, result: result}

	if len(m.Views) == 0 {
		applyForwardToPage(in, nil)
	} else {
		applyForwardPerView(in, &fwdOpts)
	}
	result.reportUnstyledKinds()
	return result
}

// applyForwardToPage applies all changes to a single page (legacy/no-views mode).
func applyForwardToPage(in forwardRenderInputs, elemFilter map[string]bool) {
	page := firstPage(in.doc)
	if page == nil {
		in.result.Warnings = append(in.result.Warnings, "no page found in document")
		return
	}
	in.page = page
	applyChangesToPage(in, elemFilter, "", "")

	// Reconcile orphaned elements: remove any element on the page whose
	// bausteinsicht_id is not present in the current model. This handles
	// cases where the sync state is missing or the model was emptied. (#110)
	reconcileOrphanedElements(page, in.flat, in.result)

	// Synchronize documentation-link icons (element Link/Decisions/DocLinks) with the model. (#543)
	synchronizeDocLinkIcons(page, in.model)

	// Show each relationship's technology on its connector. (#642)
	synchronizeConnectorTechnology(page, "", legacyConnectors(in.model.Relationships))

	// Route A→B and B→A apart, so that both labels can be read (#717).
	page.SeparateOppositeConnectors()
}

// applyForwardPerView iterates over model views and applies changes per page.
func applyForwardPerView(in forwardRenderInputs, opts *ForwardOptions) {
	drillDownLinks := buildDrillDownLinks(in.model)

	for _, viewID := range model.OrderedViewKeys(in.model) {
		applyForwardToView(in, opts, viewID, in.model.Views[viewID], drillDownLinks)
	}
}

// buildDrillDownLinks maps elementID → "data:page/id,view-<viewID>" for
// every element that is the scope of some view. If several views share a
// scope, the link goes to the one that shows most of the scope's subtree (the
// overview), and to the smallest view key on a tie, so that the choice does
// not change from one sync to the next (#661).
func buildDrillDownLinks(m *model.BausteinsichtModel) map[string]string {
	best := make(map[string]string)   // scope → chosen view key
	bestCount := make(map[string]int) // scope → elements of its subtree in that view
	for _, vID := range sortedViewKeys(m) {
		v := m.Views[vID]
		if v.Scope == "" {
			continue
		}
		count := subtreeElementsInView(m, v)
		if _, seen := best[v.Scope]; !seen || count > bestCount[v.Scope] {
			best[v.Scope], bestCount[v.Scope] = vID, count
		}
	}
	drillDownLinks := make(map[string]string, len(best))
	for scope, vID := range best {
		drillDownLinks[scope] = "data:page/id,view-" + vID
	}
	return drillDownLinks
}

// subtreeElementsInView counts the elements below v's scope that v shows.
func subtreeElementsInView(m *model.BausteinsichtModel, v model.View) int {
	resolved, err := model.ResolveView(m, &v)
	if err != nil {
		return 0
	}
	count := 0
	for _, id := range resolved {
		if strings.HasPrefix(id, v.Scope+".") {
			count++
		}
	}
	return count
}

// sortedViewKeys returns the view keys in alphabetical order.
func sortedViewKeys(m *model.BausteinsichtModel) []string {
	keys := make([]string, 0, len(m.Views))
	for k := range m.Views {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// applyForwardToView runs the full forward-sync pipeline for a single view's
// page: placement of new elements, model changes, connectors, reconciliation,
// drill-down links, back navigation, metadata/legend, and doc-link icons.
func applyForwardToView(in forwardRenderInputs, opts *ForwardOptions, viewID string, view model.View, drillDownLinks map[string]string) {
	m := in.model
	pageID := "view-" + viewID
	page := in.doc.GetPage(pageID)
	if page == nil {
		in.result.Warnings = append(in.result.Warnings, "no page found for view: "+viewID)
		return
	}
	in.page = page

	viewCopy := view
	resolved, err := model.ResolveView(m, &viewCopy)
	if err != nil {
		in.result.Warnings = append(in.result.Warnings, "resolving view "+viewID+": "+err.Error())
		return
	}

	elemSet := make(map[string]bool, len(resolved))
	for _, id := range resolved {
		elemSet[id] = true
	}

	scopeID := view.Scope

	// What the page looked like before this sync: "Last synced" is only updated if
	// the sync changed the page (#731).
	before := pageFingerprint(page, viewID)

	// --relayout: clear all managed elements from the page so
	// populateNewPage treats it as a fresh page.
	if opts != nil && opts.Relayout {
		clearPageElements(page)
	}

	if scopeID != "" {
		createScopeBoundary(scopeID, viewID, page, in.templates, in.flat, &m.Specification, in.result)
		// Include scope element in the filter so connectors targeting the
		// boundary element are rendered (#217).
		elemSet[scopeID] = true
	}

	// Nested layout renders the model's container nesting as concentric
	// containers by walking each container's children, so it needs the full
	// containment chain of every scoped element in the resolved set. A view
	// that includes a deep leaf without its intermediate container IDs (a
	// hand-written, non-wildcard include list) would otherwise leave those
	// leaves unplaced and silently dropped. Close the resolved set under the
	// missing ancestor containers (within the scope) so both placement and
	// reconciliation keep them, and the rings stay robust (#571 review).
	if view.Layout == "nested" && scopeID != "" {
		var ids []string
		for id := range elemSet {
			ids = append(ids, id)
		}
		for _, id := range ids {
			for _, anc := range ancestorContainersWithinScope(id, scopeID, in.flat) {
				elemSet[anc] = true
			}
		}
	}

	// Populate resolved elements that aren't already on the page.
	// This runs BEFORE applyChangesToPage so the layout engine can
	// position elements on fresh pages. applyChangesToPage will then
	// skip Added elements that are already placed. For existing pages,
	// this handles elements newly included via view changes (#231).
	populateNewPage(in, viewID, scopeID, elemSet)

	// Re-key existing connectors whose relationship index shifted, so
	// applying changes finds them instead of creating unrouted copies.
	rekeyStaleConnectors(page, viewID, expectedViewConnectors(m, elemSet, scopeID))

	applyChangesToPage(in, elemSet, viewID, scopeID)

	// Populate connectors for relationships whose endpoints are both
	// on the page but whose connector doesn't exist yet. This handles
	// relationships involving newly populated elements (#231).
	conns := populateConnectors(in, viewID, scopeID, elemSet)

	// Remove managed connectors outside the expected set, e.g. lifted
	// connectors left behind by an index shift or a deleted relationship.
	in.result.ConnectorsDeleted += reconcileViewConnectors(page, viewID, expectedConnectorIDs(viewID, conns))

	// Show each relationship's technology as a second label on its connector.
	synchronizeConnectorTechnology(page, viewID, conns)

	// Route A→B and B→A apart, so that both labels can be read (#717).
	page.SeparateOppositeConnectors()

	// Reconciliation: remove elements on the page that are no longer
	// in the resolved view (e.g., after exclude list changes). #102
	reconcileViewPage(page, elemSet, in.flat, scopeID, viewID, in.result)

	// Set drill-down links on elements that have a detail view. (#198)
	// Drill-down links take priority over user-defined element links (ADR-009).
	in.result.Warnings = append(in.result.Warnings, applyDrillDownLinks(page, drillDownLinks)...)

	// Create back-navigation button on detail views (views with scope). (#198)
	if scopeID != "" {
		createBackNavButton(page, viewID, scopeID, m)
	}

	// Create metadata and legend boxes on each view page. (#233)
	applyViewMetadataAndLegend(in, opts, viewID, view, elemSet)

	// Synchronize documentation-link icons (element Link/Decisions/DocLinks) with the model. (#543)
	synchronizeDocLinkIcons(page, m)

	// Synchronize the view-level DocLinks icon row (e.g. PRD/persona links for the whole page). (#543)
	synchronizeViewDocLinkIcons(page, viewID, view)

	// A sync that changed the page is the last sync of the page: the box says when.
	metadataEnabled := m.Config.Metadata == nil || *m.Config.Metadata
	if metadataEnabled && opts != nil && pageFingerprint(page, viewID) != before {
		if refreshSyncTime(page, viewID, opts.SyncTime) {
			in.result.MetadataUpdated++
		}
	}
}

// applyViewMetadataAndLegend creates the metadata and legend boxes on page,
// if enabled by config. (#233)
func applyViewMetadataAndLegend(in forwardRenderInputs, opts *ForwardOptions, viewID string, view model.View, elemSet map[string]bool) {
	m := in.model
	metadataEnabled := m.Config.Metadata == nil || *m.Config.Metadata
	legendEnabled := m.Config.Legend == nil || *m.Config.Legend

	if metadataEnabled && opts != nil {
		if createMetadata(in.page, viewID, view, m.Config, opts.ModelPath, opts.SyncTime) {
			in.result.MetadataUpdated++
		}
	}
	if legendEnabled {
		if createLegend(in.page, viewID, m.Specification, in.templates, elemSet, in.flat) {
			in.result.MetadataUpdated++
		}
	}
}

// populateNewPage creates elements on a view page for all elements in
// the view's resolved set that aren't already present.
// For new pages, this populates elements already in sync state (#184, #188).
// For existing pages, this adds elements newly included via view changes (#231).
func populateNewPage(in forwardRenderInputs, viewID, scopeID string, elemSet map[string]bool) {
	toPlace := collectElementsToPlace(in.page, scopeID, elemSet)
	// An element the user deleted everywhere in draw.io is removed from the
	// model by reverse sync in this same run; drawing it again would leave a
	// shape that no model element owns, and the next sync would import it as a
	// new element (#720).
	toPlace = withoutDeletedInDrawio(toPlace, in.cs)
	if len(toPlace) == 0 {
		return
	}

	if isFreshPage(in.page, scopeID) {
		layoutMode := viewLayoutMode(in.model, in.page.ID())
		placeElementsWithLayout(in, viewID, scopeID, toPlace, layoutMode)
	} else {
		placeElementsIncrementally(in, viewID, scopeID, toPlace)
	}
}

// withoutDeletedInDrawio drops the element IDs whose deletion in draw.io is part
// of cs.
func withoutDeletedInDrawio(ids []string, cs *ChangeSet) []string {
	if cs == nil || len(cs.DrawioElementChanges) == 0 {
		return ids
	}
	deleted := make(map[string]bool)
	for _, ch := range cs.DrawioElementChanges {
		if ch.Type == Deleted {
			deleted[ch.ID] = true
		}
	}
	kept := ids[:0:0]
	for _, id := range ids {
		if !deleted[id] {
			kept = append(kept, id)
		}
	}
	return kept
}

// collectElementsToPlace returns the elements of elemSet that still need to
// be placed on page: not the scope element itself, and not already present.
func collectElementsToPlace(page *drawio.Page, scopeID string, elemSet map[string]bool) []string {
	var toPlace []string
	for id := range elemSet {
		if id == scopeID {
			continue
		}
		if page.FindElement(id) != nil {
			continue
		}
		toPlace = append(toPlace, id)
	}
	return toPlace
}

// isFreshPage reports whether page has no existing bausteinsicht elements
// besides the scope boundary, which is created before populateNewPage runs.
func isFreshPage(page *drawio.Page, scopeID string) bool {
	nonBoundaryCount := 0
	for _, obj := range page.FindAllElements() {
		if obj.SelectAttrValue(attrBausteinsichtID, "") != scopeID || scopeID == "" {
			nonBoundaryCount++
		}
	}
	return nonBoundaryCount == 0
}

// viewLayoutMode looks up the layout mode of the view whose page ID is pageID.
func viewLayoutMode(m *model.BausteinsichtModel, pageID string) string {
	for vID, v := range m.Views {
		if "view-"+vID == pageID {
			return v.Layout
		}
	}
	return ""
}

// placeElementsWithLayout uses the layout engine to position toPlace on a
// fresh page, resizing the scope boundary to fit if the engine computed
// boundary dimensions.
func placeElementsWithLayout(in forwardRenderInputs, viewID, scopeID string, toPlace []string, layoutMode string) {
	m := in.model
	lr := computeLayout(toPlace, in.flat, in.templates, m.ElementOrder, scopeID, layoutMode, m.Relationships)

	if scopeID != "" && lr.BoundaryWidth > 0 && lr.BoundaryHeight > 0 {
		resizeScopeBoundary(in.page, scopeID, lr.BoundaryX, lr.BoundaryY, lr.BoundaryWidth, lr.BoundaryHeight)
	}

	sort.Strings(toPlace)
	for _, id := range toPlace {
		pos, ok := lr.Positions[id]
		if !ok {
			continue
		}
		placeSingleElement(in, id, viewID, scopeID, position{X: pos.X, Y: pos.Y}, false)
	}

	// Nested layout ("layout": "nested"): placeSingleElement parents every
	// element to the scope boundary. Re-parent each element to its immediate
	// container and size the intermediate containers so draw.io renders true
	// multi-level (concentric) containment. Positions from computeNestedLayout
	// are already relative to each element's immediate parent.
	for id, parentID := range lr.ParentOf {
		if parentID != scopeID {
			setCellParent(in.page, id, scopedCellID(viewID, parentID))
		}
	}
	for id, sz := range lr.ContainerSizes {
		setCellSize(in.page, id, sz.W, sz.H)
	}
}

// placeElementsIncrementally falls back to cursor-based grid placement for
// elements newly included on an existing (non-fresh) page.
func placeElementsIncrementally(in forwardRenderInputs, viewID, scopeID string, toPlace []string) {
	page := in.page
	pl := computePlacement(page)
	pl.childCount[scopeID] = countScopeChildren(page, viewID, scopeID)
	initialChildCount := pl.childCount[scopeID]
	for _, id := range toPlace {
		applyElementAdded(in, id, viewID, scopeID, &pl)
	}
	// Expand only when new children were added in this pass (#330).
	if scopeID != "" && pl.childCount[scopeID] > initialChildCount {
		expandScopeToFitChildren(page, scopeID, viewID)
	}
}

// connectorStyle returns baseStyle merged with "dashed=1;" if the given
// relationship kind is defined in the specification with Dashed: true (#518).
// Uses mergeStyles so a baseStyle that already sets dashed= (e.g. from a
// user-edited connector template) is overridden rather than duplicated.
func connectorStyle(baseStyle, kind string, spec *model.Specification) string {
	if !spec.IsDashed(kind) {
		return baseStyle
	}
	return mergeStyles(baseStyle, "dashed=1;")
}

// populateConnectors creates the expected connectors (see
// expectedViewConnectors) whose (possibly lifted) endpoints are both on the
// page but no connector exists yet. This ensures relationships involving
// newly populated elements are rendered (#231). It returns the expected set
// so stale connectors can be reconciled against it.
func populateConnectors(in forwardRenderInputs, viewID, scopeID string, elemSet map[string]bool) []viewConnector {
	deleted := deletedInDrawio(in.cs)
	var conns []viewConnector
	for _, vc := range expectedViewConnectors(in.model, elemSet, scopeID) {
		// A relationship whose connector the user deleted everywhere in draw.io
		// is removed from the model by reverse sync in this same run; drawing
		// the connector again would leave one behind that no relationship
		// owns, and the next sync would import it as a new relationship (#719).
		if deleted[vc.index] {
			continue
		}
		conns = append(conns, vc)
		createConnectorIfAbsent(in, viewID, vc.from, vc.to, vc.index, vc.label, vc.dashed)
	}
	return conns
}

// deletedInDrawio returns the model indexes of the relationships whose
// connectors were deleted in draw.io (and that reverse sync will therefore
// remove from the model).
func deletedInDrawio(cs *ChangeSet) map[int]bool {
	deleted := make(map[int]bool)
	if cs == nil {
		return deleted
	}
	for _, ch := range cs.DrawioRelationshipChanges {
		if ch.Type == Deleted {
			deleted[ch.Index] = true
		}
	}
	return deleted
}

// computeDashedPairs precomputes, per lifted (from,to) pair, whether ANY
// contributing relationship is dashed. Multiple relationships can collapse
// onto the same rendered connector (endpoint lifting); without this, only
// the first-processed relationship's kind would decide the connector's
// style, making it depend on m.Relationships array order (#518).
func computeDashedPairs(m *model.BausteinsichtModel, elemSet map[string]bool, scopeID string) map[string]bool {
	dashedForPair := make(map[string]bool)
	for _, rel := range m.Relationships {
		from, to, ok := liftModelRelationshipEndpoints(rel, elemSet, scopeID)
		if !ok {
			continue
		}
		if m.Specification.IsDashed(rel.Kind) {
			dashedForPair[from+"->"+to] = true
		}
	}
	return dashedForPair
}

// liftModelRelationshipEndpoints applies view-filter lifting to rel's
// endpoints and reports whether the connector should still be processed:
// false if either endpoint lifts to nothing in view, lifting collapses the
// relationship into a self-loop, or the relationship crosses the scope
// boundary to an external element.
func liftModelRelationshipEndpoints(rel model.Relationship, elemSet map[string]bool, scopeID string) (from, to string, ok bool) {
	from = liftEndpoint(rel.From, elemSet)
	to = liftEndpoint(rel.To, elemSet)
	if from == "" || to == "" {
		return "", "", false
	}
	// Skip self-referencing lifted relationships.
	if from == to && (from != rel.From || to != rel.To) {
		return "", "", false
	}
	// Skip connectors between the scope boundary and external elements.
	// The boundary is a visual container — scope↔external relationships
	// belong in the parent view. Child↔scope connections are allowed.
	if scopeID != "" && isScopeExternalConnector(from, to, scopeID) {
		return "", "", false
	}
	if liftedOntoScope(rel.From, from, scopeID) || liftedOntoScope(rel.To, to, scopeID) {
		return "", "", false
	}
	return from, to, true
}

// liftedOntoScope reports whether lifting moved endpoint orig onto the view's
// scope boundary. The boundary encloses every element on the page, so a
// connector to it carries no information; the relationship belongs to a view
// that shows both endpoints. A relationship that targets the scope element in
// the model (orig == scopeID) is kept (#217).
func liftedOntoScope(orig, lifted, scopeID string) bool {
	return scopeID != "" && lifted == scopeID && orig != scopeID
}

// createConnectorIfAbsent creates the connector for a (possibly lifted)
// relationship on page, unless a connector already exists at that index.
func createConnectorIfAbsent(in forwardRenderInputs, viewID, from, to string, index int, label string, dashed bool) {
	srcRef := scopedCellID(viewID, from)
	tgtRef := scopedCellID(viewID, to)
	if in.page.FindConnector(srcRef, tgtRef, index) != nil {
		return // Already exists.
	}
	style := in.templates.GetConnectorStyle()
	if dashed {
		style = mergeStyles(style, "dashed=1;")
	}
	data := drawio.ConnectorData{
		From:      from,
		To:        to,
		Label:     label,
		SourceRef: srcRef,
		TargetRef: tgtRef,
		Index:     index,
	}
	in.page.CreateConnector(data, style)
	in.result.ConnectorsCreated++
}

// scopedCellID returns a page-scoped cell ID to ensure file-wide uniqueness.
// If viewID is empty, returns the raw element ID (legacy mode).
func scopedCellID(viewID, elemID string) string {
	if viewID == "" {
		return elemID
	}
	return viewID + "--" + elemID
}

// isChildOf returns true if id is a direct or nested child of parentID.
// Example: isChildOf("shop.api", "shop") → true
func isChildOf(id, parentID string) bool {
	return strings.HasPrefix(id, parentID+".")
}

// ancestorContainersWithinScope returns the container IDs strictly between
// scopeID and id (both excluded), in outer→inner order, that exist in flat.
// Example: ("a.b.c.d", "a") → ["a.b", "a.b.c"] (those present in flat).
// Used by the nested layout to ensure every intermediate container of a scoped
// element is placed, so a deep leaf included without its parents still renders.
func ancestorContainersWithinScope(id, scopeID string, flat map[string]*model.Element) []string {
	if scopeID == "" || !strings.HasPrefix(id, scopeID+".") {
		return nil
	}
	parts := strings.Split(id[len(scopeID)+1:], ".")
	var out []string
	prefix := scopeID
	for i := 0; i < len(parts)-1; i++ { // exclude id's own last segment
		prefix += "." + parts[i]
		if _, ok := flat[prefix]; ok {
			out = append(out, prefix)
		}
	}
	return out
}

// isScopeExternalConnector returns true if one endpoint is the scope and
// the other is NOT a child of the scope. Child↔scope connections are allowed,
// but scope↔external connections should be shown in the parent view.
func isScopeExternalConnector(from, to, scopeID string) bool {
	if from == scopeID && !isChildOf(to, scopeID) {
		return true
	}
	if to == scopeID && !isChildOf(from, scopeID) {
		return true
	}
	return false
}

// liftEndpoint returns id if it is in elemFilter. Otherwise it walks up the
// parent chain (by removing the last dot-segment) until a parent is found in
// the filter. Returns "" if no ancestor is present on the page.
func liftEndpoint(id string, elemFilter map[string]bool) string {
	if elemFilter[id] {
		return id
	}
	for {
		dot := strings.LastIndex(id, ".")
		if dot < 0 {
			return ""
		}
		id = id[:dot]
		if elemFilter[id] {
			return id
		}
	}
}

// createScopeBoundary creates a boundary/swimlane element for the scope element
// of a view (e.g., the parent system in a container view).
// spec provides tag definitions for applying tag-based styles.
func createScopeBoundary(
	scopeID, viewID string,
	page *drawio.Page,
	templates *drawio.TemplateSet,
	flat map[string]*model.Element,
	spec *model.Specification,
	result *ForwardResult,
) {
	// Skip if already present on the page.
	if page.FindElement(scopeID) != nil {
		return
	}

	elem, ok := flat[scopeID]
	if !ok {
		result.Warnings = append(result.Warnings, "scope element not found in model: "+scopeID)
		return
	}

	boundaryKind := elem.Kind + "_boundary"
	ts, ok := templates.GetBoundaryStyle(boundaryKind)
	if !ok {
		ts = drawio.TemplateStyle{Width: 400, Height: 300}
		result.Warnings = append(result.Warnings, "no boundary template for kind: "+boundaryKind)
	}

	baseStyle := ts.Style
	// Apply tag-based styles if any tags are defined on the element
	if spec != nil && len(elem.Tags) > 0 {
		baseStyle = applyTagStyles(elem, spec, baseStyle)
	}

	style := baseStyle
	width := ts.Width
	if width == 0 {
		width = 400
	}
	height := ts.Height
	if height == 0 {
		height = 300
	}

	data := drawio.ElementData{
		ID:          scopeID,
		CellID:      scopedCellID(viewID, scopeID),
		Kind:        boundaryKind,
		Title:       elem.Title,
		Technology:  elem.Technology,
		Description: elem.Description,
		X:           elementGap,
		Y:           elementGap,
		Width:       width,
		Height:      height,
		// Boundaries don't use sub-cells — they use the swimlane header for the label.
	}

	if err := page.CreateElement(data, style); err != nil {
		result.Warnings = append(result.Warnings, "failed to create scope boundary "+scopeID+": "+err.Error())
	}
}

// applyChangesToPage applies element and relationship changes to a single page.
// If elemFilter is nil, all changes are applied. Otherwise only elements in the
// filter set are processed, and relationships are only created when both
// endpoints are in the filter set.
// viewID is used to scope cell IDs for file-wide uniqueness (empty = legacy).
// scopeID identifies the boundary element for parenting children (empty = no scope).
// spec provides tag definitions for applying tag-based styles.
func applyChangesToPage(in forwardRenderInputs, elemFilter map[string]bool, viewID, scopeID string) {
	page := in.page
	pl := computePlacement(page)
	pl.childCount[scopeID] = countScopeChildren(page, viewID, scopeID)
	initialChildCount := pl.childCount[scopeID]

	applyModelElementChanges(in, elemFilter, viewID, scopeID, &pl)
	applyModelRelationshipChanges(in, elemFilter, viewID, scopeID)

	// Expand scope boundary to fit any children added in this pass (#330).
	if scopeID != "" && pl.childCount[scopeID] > initialChildCount {
		expandScopeToFitChildren(page, scopeID, viewID)
	}
}

// applyModelElementChanges applies Added/Modified/Deleted element changes from cs to page.
func applyModelElementChanges(in forwardRenderInputs, elemFilter map[string]bool, viewID, scopeID string, pl *placement) {
	for _, ch := range in.cs.ModelElementChanges {
		switch ch.Type {
		case Added:
			if elemFilter != nil && !elemFilter[ch.ID] {
				continue
			}
			applyElementAdded(in, ch.ID, viewID, scopeID, pl)
		case Modified:
			if elemFilter != nil && !elemFilter[ch.ID] && ch.ID != scopeID {
				continue
			}
			applyElementModified(ch, in.page, in.templates, in.flat, in.result)
		case Deleted:
			applyElementDeleted(ch, viewID, in.page, in.result)
		}
	}
}

// applyElementDeleted removes ch's element from page, if present. Deleted
// elements are removed from all pages where they exist, regardless of the
// current view filter — a deleted element is no longer in the model, so it
// can't appear in any view's resolved set. We just check if it exists on
// this page.
func applyElementDeleted(ch ElementChange, viewID string, page *drawio.Page, result *ForwardResult) {
	cellID := scopedCellID(viewID, ch.ID)
	if page.FindElement(ch.ID) != nil {
		// Delete connectors referencing this element's cell ID before
		// removing the element itself. (#101)
		result.ConnectorsDeleted += countConnectorsFor(page, cellID)
		page.DeleteConnectorsFor(cellID)
		page.DeleteElement(ch.ID)
		result.ElementsDeleted++
	}
}

// applyModelRelationshipChanges applies relationship changes in two passes:
// direct first, then lifted. This ensures that when a direct relationship
// (e.g., api→db) and a lifted relationship (e.g., api.catalog→db lifted to
// api→db) map to the same pair, the direct one's label is used for the
// connector.
func applyModelRelationshipChanges(in forwardRenderInputs, elemFilter map[string]bool, viewID, scopeID string) {
	liftedSeen := make(map[string]bool)
	for pass := 0; pass < 2; pass++ {
		for _, ch := range in.cs.ModelRelationshipChanges {
			if ch.Type == Deleted {
				if pass == 0 {
					applyRelationshipDeleted(ch, viewID, in.page, in.result)
				}
				continue
			}
			applyRelationshipUpsert(in, ch, pass, elemFilter, viewID, scopeID, liftedSeen)
		}
	}
}

// applyRelationshipDeleted removes the connector for a deleted relationship.
// It uses scoped cell IDs to find and remove the connector directly — the
// original endpoints may no longer be in the view's element filter, so
// lifting is bypassed entirely.
func applyRelationshipDeleted(ch RelationshipChange, viewID string, page *drawio.Page, result *ForwardResult) {
	fromRef := scopedCellID(viewID, ch.From)
	toRef := scopedCellID(viewID, ch.To)
	if page.FindConnector(fromRef, toRef, ch.Index) != nil {
		page.DeleteConnector(fromRef, toRef, ch.Index)
		result.ConnectorsDeleted++
	}
}

// applyRelationshipUpsert applies a single Added/Modified relationship change
// for one pass of the two-pass direct/lifted processing in
// applyModelRelationshipChanges.
func applyRelationshipUpsert(in forwardRenderInputs, ch RelationshipChange, pass int, elemFilter map[string]bool, viewID, scopeID string, liftedSeen map[string]bool) {
	from, to, ok := liftRelationshipEndpoints(ch, elemFilter, scopeID)
	if !ok {
		return
	}
	isLifted := from != ch.From || to != ch.To
	if pass == 0 && isLifted {
		return // First pass: only direct relationships
	}
	if pass == 1 && !isLifted {
		return // Second pass: only lifted relationships
	}

	page := in.page
	spec := &in.model.Specification
	switch ch.Type {
	case Added:
		if isDuplicateLiftedRelationship(from, to, isLifted, liftedSeen) {
			return
		}
		lifted := RelationshipChange{From: from, To: to, Index: ch.Index, Type: ch.Type, NewValue: ch.NewValue, Kind: ch.Kind}
		applyRelAdded(lifted, viewID, page, in.templates, spec, in.result)
	case Modified:
		// View connectors carry page-scoped cell IDs (rel-<view>--…); with
		// unscoped endpoints the lookup missed and model edits never
		// reached view pages (#655).
		from, to = scopedCellID(viewID, from), scopedCellID(viewID, to)
		page.UpdateConnectorLabel(from, to, ch.Index, ch.NewValue)
		// Recompute style from the template base rather than patching the
		// existing style, so a kind change that flips dashed on or off is
		// reflected either way (#518), mirroring UpdateElementKind's
		// full-replacement approach.
		page.SetConnectorStyle(from, to, ch.Index, connectorStyle(in.templates.GetConnectorStyle(), ch.Kind, spec))
		in.result.ConnectorsUpdated++
	}
}

// liftRelationshipEndpoints applies view-filter lifting to ch's endpoints and
// reports whether the relationship should still be processed. It returns
// ok=false for relationships that lift to nothing in view, collapse to a
// self-loop introduced by lifting, or cross the scope boundary to an
// external element.
func liftRelationshipEndpoints(ch RelationshipChange, elemFilter map[string]bool, scopeID string) (from, to string, ok bool) {
	from, to = ch.From, ch.To
	if elemFilter == nil {
		return from, to, true
	}
	from = liftEndpoint(from, elemFilter)
	to = liftEndpoint(to, elemFilter)
	if from == "" || to == "" || (from == to && (from != ch.From || to != ch.To)) {
		return "", "", false
	}
	// Skip connectors between scope boundary and externals.
	if scopeID != "" && isScopeExternalConnector(from, to, scopeID) {
		return "", "", false
	}
	if liftedOntoScope(ch.From, from, scopeID) || liftedOntoScope(ch.To, to, scopeID) {
		return "", "", false
	}
	return from, to, true
}

// isDuplicateLiftedRelationship reports whether an Added relationship should
// be skipped as a duplicate. Only lifted relationships are deduplicated —
// when multiple child relationships (e.g., a.x→b.z and a.y→b.z) are lifted
// to the same parent pair (a→b), only one connector should be created.
// Direct (non-lifted) relationships with the same pair must not be
// deduplicated. (#142) The pair is also recorded for direct relationships so
// lifted ones targeting the same pair are suppressed in pass 1. (#197)
func isDuplicateLiftedRelationship(from, to string, isLifted bool, liftedSeen map[string]bool) bool {
	pairKey := from + "->" + to
	if isLifted && liftedSeen[pairKey] {
		return true
	}
	liftedSeen[pairKey] = true
	return false
}

// firstPage returns the first page in doc, or nil if there are none.
func firstPage(doc *drawio.Document) *drawio.Page {
	pages := doc.Pages()
	if len(pages) == 0 {
		return nil
	}
	return pages[0]
}

// placement tracks where the next new element should be placed.
type placement struct {
	nextX      float64
	nextY      float64
	childCount map[string]int // tracks number of children per parent for grid layout (#330)
}

// countScopeChildren returns how many draw.io cells are currently parented to
// scopeID on page. Used to seed the grid-layout childCount so newly added
// children start at the next free slot rather than slot 0 (#330).
// Returns 0 when scopeID is empty (top-level elements use cursor-based layout).
func countScopeChildren(page *drawio.Page, viewID, scopeID string) int {
	if scopeID == "" {
		return 0
	}
	parentCellID := scopedCellID(viewID, scopeID)
	count := 0
	for _, obj := range page.FindAllElements() {
		if cell := obj.FindElement("mxCell"); cell != nil {
			if cell.SelectAttrValue("parent", "") == parentCellID {
				count++
			}
		}
	}
	return count
}

// computePlacement scans the cells of a page and returns a placement
// state positioned one row below all existing content.
func computePlacement(page *drawio.Page) placement {
	// Everything on the page counts, not only the elements: the metadata box,
	// the legend and the doc-link icon row have no bausteinsicht_id and sit
	// below the content, so a new element would land on them (#824).
	maxY := computeMaxY(page)

	startY := maxY
	if maxY > 0 {
		startY = maxY + elementGap
	}
	return placement{
		nextX:      elementGap,
		nextY:      startY,
		childCount: make(map[string]int),
	}
}

// applyElementAdded creates a new element on page with a visual new-element marker.
// If scopeID is set and the element is a child of the scope, it is parented to the
// scope boundary cell.
// The page, templates, flattened model, result and the specification (tag
// definitions for tag-based styles) come from in.
func applyElementAdded(in forwardRenderInputs, id, viewID, scopeID string, pl *placement) {
	page, templates, flat, spec, result := in.page, in.templates, in.flat, &in.model.Specification, in.result
	// Skip layout/creation if element already exists on the page (prevents duplicates on sync
	// state reset, #141). Still update content so model values are applied (e.g. description
	// truncation kicks in even on existing elements after a state reset).
	if page.FindElement(id) != nil {
		if elem, ok := flat[id]; ok {
			page.UpdateElement(id, drawio.ElementData{
				Title:       elem.Title,
				Technology:  elem.Technology,
				Description: elem.Description,
				Link:        elem.Link,
			})
		}
		return
	}

	elem, ts, baseStyle, ok := lookupElementStyle(id, flat, templates, spec, result)
	if !ok {
		return
	}
	style := mergeStyles(baseStyle, newElementMarker)

	// For child elements, use relative coordinates within the parent.
	// Position children in a grid starting at (20, 80) inside the parent boundary (#330).
	// childCount is seeded with the number of children already on the page, so newly
	// added children are assigned the next free slot (N, N+1, …) rather than slot 0.
	// This heuristic assumes existing children occupy slots 0..N-1 in consecutive order.
	// Children repositioned by the draw.io layout engine can sit at arbitrary coordinates,
	// so a seeded slot may in principle overlap a layout-placed child; no such overlap
	// has been observed in practice.
	x, y := pl.nextX, pl.nextY
	isChild := scopeID != "" && isChildOf(id, scopeID)
	if isChild {
		childIndex := pl.childCount[scopeID]
		x = childStartX + float64(childIndex%childGridCols)*childSpacingX
		y = childStartY + float64(childIndex/childGridCols)*childSpacingY
		pl.childCount[scopeID]++
	}

	data := buildElementData(id, viewID, scopeID, elem, ts, x, y)
	if err := page.CreateElement(data, style); err != nil {
		result.Warnings = append(result.Warnings, "failed to create element "+id+": "+err.Error())
		return
	}

	if !isChild {
		pl.nextX += data.Width + elementGap
	}
	result.ElementsCreated++
}

// placeSingleElement creates a new element at specific coordinates (used by layout engine).
func placeSingleElement(in forwardRenderInputs, id, viewID, scopeID string, at position, markNew bool) {
	page, templates, flat, spec, result := in.page, in.templates, in.flat, &in.model.Specification, in.result
	x, y := at.X, at.Y
	if page.FindElement(id) != nil {
		return
	}

	elem, ts, baseStyle, ok := lookupElementStyle(id, flat, templates, spec, result)
	if !ok {
		return
	}

	style := baseStyle
	if markNew {
		style = mergeStyles(baseStyle, newElementMarker)
	}

	data := buildElementData(id, viewID, scopeID, elem, ts, x, y)
	if err := page.CreateElement(data, style); err != nil {
		result.Warnings = append(result.Warnings, "failed to create element "+id+": "+err.Error())
		return
	}

	result.ElementsCreated++
}

// resizeScopeBoundary updates the geometry and position of an existing scope boundary element.
func resizeScopeBoundary(page *drawio.Page, scopeID string, x, y, width, height float64) {
	obj := page.FindElement(scopeID)
	if obj == nil {
		return
	}
	cell := obj.FindElement("mxCell")
	if cell == nil {
		return
	}
	geo := cell.FindElement("mxGeometry")
	if geo == nil {
		return
	}
	geo.CreateAttr("x", strconv.FormatFloat(x, 'f', -1, 64))
	geo.CreateAttr("y", strconv.FormatFloat(y, 'f', -1, 64))
	geo.CreateAttr("width", strconv.FormatFloat(width, 'f', -1, 64))
	geo.CreateAttr("height", strconv.FormatFloat(height, 'f', -1, 64))
}

// setCellParent re-parents an element's draw.io cell to parentCellID (used by
// the nested layout to build multi-level containment).
func setCellParent(page *drawio.Page, elemID, parentCellID string) {
	obj := page.FindElement(elemID)
	if obj == nil {
		return
	}
	cell := obj.FindElement("mxCell")
	if cell == nil {
		return
	}
	cell.CreateAttr("parent", parentCellID)
}

// setCellSize sets an element's cell width/height (used by the nested layout to
// size intermediate containers to fit their children).
func setCellSize(page *drawio.Page, elemID string, w, h float64) {
	obj := page.FindElement(elemID)
	if obj == nil {
		return
	}
	cell := obj.FindElement("mxCell")
	if cell == nil {
		return
	}
	geo := cell.FindElement("mxGeometry")
	if geo == nil {
		return
	}
	geo.CreateAttr("width", strconv.FormatFloat(w, 'f', -1, 64))
	geo.CreateAttr("height", strconv.FormatFloat(h, 'f', -1, 64))
}

// expandScopeToFitChildren resizes the scope boundary so all child elements
// currently parented to it remain within bounds. Only expands, never shrinks (#330).
func expandScopeToFitChildren(page *drawio.Page, scopeID, viewID string) {
	parentCellID := scopedCellID(viewID, scopeID)

	maxRight, maxBottom := computeChildBounds(page, parentCellID)
	if maxRight == 0 && maxBottom == 0 {
		return
	}

	obj := page.FindElement(scopeID)
	if obj == nil {
		return
	}
	cell := obj.FindElement("mxCell")
	if cell == nil {
		return
	}
	geo := cell.FindElement("mxGeometry")
	if geo == nil {
		return
	}

	currentW, _ := strconv.ParseFloat(geo.SelectAttrValue("width", "0"), 64)
	currentH, _ := strconv.ParseFloat(geo.SelectAttrValue("height", "0"), 64)
	if maxRight > currentW {
		geo.CreateAttr("width", strconv.FormatFloat(maxRight, 'f', -1, 64))
	}
	if maxBottom > currentH {
		geo.CreateAttr("height", strconv.FormatFloat(maxBottom, 'f', -1, 64))
	}
}

// computeChildBounds returns the maximum right/bottom extent (plus
// childStartX padding) of all elements parented to parentCellID on page.
func computeChildBounds(page *drawio.Page, parentCellID string) (maxRight, maxBottom float64) {
	for _, obj := range page.FindAllElements() {
		cell := obj.FindElement("mxCell")
		if cell == nil {
			continue
		}
		if cell.SelectAttrValue("parent", "") != parentCellID {
			continue
		}
		geo := cell.FindElement("mxGeometry")
		if geo == nil {
			continue
		}
		x, _ := strconv.ParseFloat(geo.SelectAttrValue("x", "0"), 64)
		y, _ := strconv.ParseFloat(geo.SelectAttrValue("y", "0"), 64)
		w, _ := strconv.ParseFloat(geo.SelectAttrValue("width", "0"), 64)
		h, _ := strconv.ParseFloat(geo.SelectAttrValue("height", "0"), 64)
		if right := x + w + childStartX; right > maxRight {
			maxRight = right
		}
		if bottom := y + h + childStartX; bottom > maxBottom {
			maxBottom = bottom
		}
	}
	return maxRight, maxBottom
}

// clearPageElements removes all managed bausteinsicht elements and connectors
// from a page. Used by --relayout to allow the layout engine to reposition
// everything from scratch.
func clearPageElements(page *drawio.Page) {
	root := page.Root()
	if root == nil {
		return
	}
	// Collect elements to remove (cannot modify tree while iterating).
	var toRemove []*etree.Element
	for _, obj := range root.SelectElements("object") {
		if obj.SelectAttrValue(attrBausteinsichtID, "") != "" {
			toRemove = append(toRemove, obj)
		}
	}
	for _, cell := range root.SelectElements("mxCell") {
		if strings.HasPrefix(cell.SelectAttrValue("id", ""), "rel-") {
			toRemove = append(toRemove, cell)
		}
	}
	for _, el := range toRemove {
		root.RemoveChild(el)
	}
}

// subCellsFromTemplate creates SubCellTemplates from a TemplateStyle.
// Returns nil if the template has no sub-cell definitions.
func subCellsFromTemplate(ts drawio.TemplateStyle) *drawio.SubCellTemplates {
	if ts.TitleStyle == nil {
		return nil
	}
	return &drawio.SubCellTemplates{
		Title: ts.TitleStyle,
		Tech:  ts.TechStyle,
		Desc:  ts.DescStyle,
	}
}

// resolveElementFields returns the display values to write for a Modified element change.
// When ch.Field is set, it reads current draw.io values and overrides only the one changed
// field to avoid overwriting concurrent draw.io edits to other fields. (#109)
func resolveElementFields(ch ElementChange, page *drawio.Page, elem *model.Element) (title, technology, description string) {
	title = elem.Title
	technology = elem.Technology
	description = elem.Description

	if ch.Field == "" {
		return
	}
	obj := page.FindElement(ch.ID)
	if obj == nil {
		return
	}
	curTitle, curTech, curDesc := page.ReadElementFields(obj)
	if curTooltip := obj.SelectAttrValue("tooltip", ""); curDesc == "" {
		curDesc = curTooltip
	}
	title, technology, description = curTitle, curTech, curDesc
	switch ch.Field {
	case fieldTitle:
		title = elem.Title
	case fieldTechnology:
		technology = elem.Technology
	case fieldDescription:
		description = elem.Description
	}
	return
}

// lookupElementStyle resolves the model element, template style, and computed base style
// for a given element ID. Returns ok=false and appends a warning if the element is unknown.
func lookupElementStyle(
	id string,
	flat map[string]*model.Element,
	templates *drawio.TemplateSet,
	spec *model.Specification,
	result *ForwardResult,
) (elem *model.Element, ts drawio.TemplateStyle, baseStyle string, ok bool) {
	e, exists := flat[id]
	if !exists {
		result.Warnings = append(result.Warnings, "element not found in model: "+id)
		return nil, drawio.TemplateStyle{}, "", false
	}
	style, styleOk := templates.GetStyle(e.Kind)
	if !styleOk {
		style = drawio.TemplateStyle{Width: defaultWidth, Height: defaultHeight}
		result.noteUnstyled(e.Kind, id)
	}
	bs := style.Style
	if spec != nil && len(e.Tags) > 0 {
		bs = applyTagStyles(e, spec, bs)
	}
	return e, style, bs, true
}

// buildElementData constructs the drawio.ElementData for placing a model element on a page.
// Width and height default to package-level defaults when the template specifies zero.
func buildElementData(id, viewID, scopeID string, elem *model.Element, ts drawio.TemplateStyle, x, y float64) drawio.ElementData {
	w := ts.Width
	if w == 0 {
		w = defaultWidth
	}
	h := ts.Height
	if h == 0 {
		h = defaultHeight
	}
	data := drawio.ElementData{
		ID:          id,
		CellID:      scopedCellID(viewID, id),
		Kind:        elem.Kind,
		Title:       elem.Title,
		Technology:  elem.Technology,
		Description: elem.Description,
		Link:        elem.Link,
		X:           x,
		Y:           y,
		Width:       w,
		Height:      h,
		SubCells:    subCellsFromTemplate(ts),
	}
	if scopeID != "" && isChildOf(id, scopeID) {
		data.ParentID = scopedCellID(viewID, scopeID)
	}
	return data
}

// applyElementModified updates the changed field of an existing element.
func applyElementModified(
	ch ElementChange,
	page *drawio.Page,
	templates *drawio.TemplateSet,
	flat map[string]*model.Element,
	result *ForwardResult,
) {
	elem, ok := flat[ch.ID]
	if !ok {
		result.Warnings = append(result.Warnings, "element not found in model for update: "+ch.ID)
		return
	}

	// Handle kind changes separately (only updates attribute and style).
	if ch.Field == "kind" {
		ts, ok := templates.GetStyle(elem.Kind)
		if ok {
			page.UpdateElementKind(ch.ID, elem.Kind, ts.Style)
		} else {
			page.UpdateElementKind(ch.ID, elem.Kind, "")
		}
		result.ElementsUpdated++
		return
	}

	title, technology, description := resolveElementFields(ch, page, elem)
	page.UpdateElement(ch.ID, drawio.ElementData{
		ID:          ch.ID,
		Title:       title,
		Technology:  technology,
		Description: description,
		Link:        elem.Link,
	})
	result.ElementsUpdated++
}

// countConnectorsFor counts the number of connectors on page where source or
// target matches cellID. This is used to increment ConnectorsDeleted before
// calling page.DeleteConnectorsFor.
func countConnectorsFor(page *drawio.Page, cellID string) int {
	n := 0
	for _, c := range page.FindAllConnectors() {
		src := c.SelectAttrValue("source", "")
		tgt := c.SelectAttrValue("target", "")
		if src == cellID || tgt == cellID {
			n++
		}
	}
	return n
}

// applyRelAdded creates a new connector on page. If the connector already
// exists (e.g., sync state was deleted), it is skipped to avoid duplicates. (#119)
func applyRelAdded(
	ch RelationshipChange,
	viewID string,
	page *drawio.Page,
	templates *drawio.TemplateSet,
	spec *model.Specification,
	result *ForwardResult,
) {
	srcRef := scopedCellID(viewID, ch.From)
	tgtRef := scopedCellID(viewID, ch.To)

	// Skip if connector already exists to prevent duplicates. (#119)
	if page.FindConnector(srcRef, tgtRef, ch.Index) != nil {
		return
	}

	style := connectorStyle(templates.GetConnectorStyle(), ch.Kind, spec)
	data := drawio.ConnectorData{
		From:      ch.From,
		To:        ch.To,
		Label:     ch.NewValue,
		SourceRef: srcRef,
		TargetRef: tgtRef,
		Index:     ch.Index,
	}
	page.CreateConnector(data, style)
	result.ConnectorsCreated++
}

// reconcileViewPage removes elements from the page that are not in the
// resolved view filter. This handles cases where view include/exclude rules
// change without corresponding model element changes (no ChangeSet entries).
// Elements not present in the flat model map are preserved — they were
// manually added by the user in draw.io and should not be deleted. (#115)
func reconcileViewPage(
	page *drawio.Page,
	elemFilter map[string]bool,
	flat map[string]*model.Element,
	scopeID, viewID string,
	result *ForwardResult,
) {
	if elemFilter == nil {
		return
	}

	for _, obj := range page.FindAllElements() {
		id := obj.SelectAttrValue(attrBausteinsichtID, "")
		if id == "" {
			continue
		}

		// Skip the scope boundary element — it's rendered separately
		// and is not subject to the normal element filter.
		if id == scopeID {
			continue
		}

		if elemFilter[id] {
			continue
		}

		// Preserve elements not in the model — they were manually added
		// by the user in draw.io and should not be deleted. (#115)
		if _, inModel := flat[id]; !inModel {
			continue
		}

		// Element is on the page but not in the view's resolved set.
		// Remove its connectors first (using scoped cell ID), then the element.
		// On view pages, connectors reference scoped cell IDs, not raw element IDs.
		cellID := scopedCellID(viewID, id)
		result.ConnectorsDeleted += countConnectorsFor(page, cellID)
		page.DeleteConnectorsFor(cellID)

		page.DeleteElement(id)
		result.ElementsDeleted++
	}
}

// reconcileOrphanedElements removes elements from the page whose
// bausteinsicht_id does not exist in the current model. This is the
// no-views equivalent of reconcileViewPage and handles cases where
// sync state is missing or the model was emptied. (#110)
func reconcileOrphanedElements(
	page *drawio.Page,
	flat map[string]*model.Element,
	result *ForwardResult,
) {
	for _, obj := range page.FindAllElements() {
		id := obj.SelectAttrValue(attrBausteinsichtID, "")
		if id == "" {
			continue
		}
		if _, inModel := flat[id]; inModel {
			continue
		}
		// Element is on the page but not in the model — remove it.
		cellID := id // no view scoping in legacy mode
		result.ConnectorsDeleted += countConnectorsFor(page, cellID)
		page.DeleteConnectorsFor(cellID)
		page.DeleteElement(id)
		result.ElementsDeleted++
	}
}

// mergeStyles merges overlay style properties into a base style string.
// If both base and overlay define the same key (e.g., strokeColor), the
// overlay value wins. This prevents duplicate keys in the style string (#187).
func mergeStyles(base, overlay string) string {
	if overlay == "" {
		return base
	}
	if base == "" {
		return overlay
	}

	// overlayOrder preserves the overlay's original declaration order so the
	// merged style string is deterministic — ranging over overlayKeys
	// directly would iterate in Go's randomized map order, producing a
	// different byte sequence on every run even for identical input (found
	// via e2e testing, #519).
	overlayKeys, overlayOrder := parseStyleKeys(overlay)

	// Build result: base properties (skipping those overridden) + overlay.
	var sb strings.Builder
	writeUnoverriddenStyleParts(&sb, base, overlayKeys)
	for _, key := range overlayOrder {
		sb.WriteString(overlayKeys[key])
		sb.WriteByte(';')
	}
	return sb.String()
}

// styleKey returns the key portion of a draw.io style part ("key=value" or
// a bare flag like "dashed").
func styleKey(part string) string {
	if idx := strings.IndexByte(part, '='); idx > 0 {
		return part[:idx]
	}
	return part
}

// parseStyleKeys splits a draw.io style string into its parts, keyed by
// style property. order preserves the string's original declaration order.
func parseStyleKeys(style string) (keys map[string]string, order []string) {
	keys = make(map[string]string)
	for _, part := range strings.Split(style, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		key := styleKey(part)
		if _, exists := keys[key]; !exists {
			order = append(order, key)
		}
		keys[key] = part
	}
	return keys, order
}

// writeUnoverriddenStyleParts writes each part of the base style string to
// sb, skipping any part whose key is present in overlayKeys.
func writeUnoverriddenStyleParts(sb *strings.Builder, base string, overlayKeys map[string]string) {
	for _, part := range strings.Split(base, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, overridden := overlayKeys[styleKey(part)]; overridden {
			continue
		}
		sb.WriteString(part)
		sb.WriteByte(';')
	}
}

// applyDrillDownLinks sets the link attribute on elements that have a detail
// view (a view whose scope matches the element's bausteinsicht_id). (#198)
// Drill-down links take priority over user-defined element links (ADR-009, #483).
// Returns a warning for each element whose user-defined link is overridden.
func applyDrillDownLinks(page *drawio.Page, links map[string]string) []string {
	var warnings []string
	for _, obj := range page.FindAllElements() {
		bid := obj.SelectAttrValue(attrBausteinsichtID, "")
		drillDown, ok := links[bid]
		if !ok {
			continue
		}
		if existing := obj.SelectAttrValue("link", ""); existing != "" && existing != drillDown {
			warnings = append(warnings, "element "+bid+": user-defined link overridden by drill-down link (ADR-009)")
		}
		setAttrOn(obj, "link", drillDown)
	}
	return warnings
}

// setAttrOn sets or creates an attribute on an etree element.
func setAttrOn(el *etree.Element, key, value string) {
	for i, a := range el.Attr {
		if a.Key == key {
			el.Attr[i].Value = value
			return
		}
	}
	el.CreateAttr(key, value)
}

// createBackNavButton adds a small navigation button to a detail view page
// that links back to the parent view. The parent view is the one that
// contains the scope element. (#198)
func createBackNavButton(
	page *drawio.Page,
	viewID, scopeID string,
	m *model.BausteinsichtModel,
) {
	navCellID := navBackPrefix + viewID

	root := page.Root()
	if root == nil {
		return
	}
	if backNavButtonExists(root, navCellID) {
		return
	}

	parentViewID, parentTitle := findParentView(m, viewID, scopeID)
	if parentViewID == "" {
		return // No parent view found.
	}

	obj := root.CreateElement("object")
	obj.CreateAttr(fieldLabel, "&larr; "+parentTitle)
	obj.CreateAttr("id", navCellID)
	obj.CreateAttr("link", "data:page/id,view-"+parentViewID)

	cell := obj.CreateElement("mxCell")
	cell.CreateAttr("style", "rounded=1;fillColor=#f8cecc;strokeColor=#b85450;html=1;fontSize=10;")
	cell.CreateAttr("vertex", "1")
	cell.CreateAttr("parent", "1")

	geo := cell.CreateElement("mxGeometry")
	geo.CreateAttr("x", "20")
	geo.CreateAttr("y", "20")
	geo.CreateAttr("width", "140")
	geo.CreateAttr("height", "30")
	geo.CreateAttr("as", "geometry")
}

// backNavButtonExists reports whether a back-nav button with the given cell
// ID already exists among root's direct object children.
func backNavButtonExists(root *etree.Element, navCellID string) bool {
	for _, obj := range root.SelectElements("object") {
		if obj.SelectAttrValue("id", "") == navCellID {
			return true
		}
	}
	return false
}

// findParentView finds the view (other than viewID) that resolves to include
// scopeID — the "parent" of a detail view for back-navigation purposes. If
// several views qualify, the one with the smallest key wins, so the back link
// is the same on every sync (#661).
func findParentView(m *model.BausteinsichtModel, viewID, scopeID string) (parentViewID, parentTitle string) {
	for _, vID := range sortedViewKeys(m) {
		v := m.Views[vID]
		if vID == viewID {
			continue
		}
		viewCopy := v
		resolved, err := model.ResolveView(m, &viewCopy)
		if err != nil {
			continue
		}
		for _, id := range resolved {
			if id == scopeID {
				return vID, v.Title
			}
		}
	}
	return "", ""
}

// findElementByID finds an element in the model by its dot-path ID (e.g., "system.backend.api")
func findElementByID(m *model.BausteinsichtModel, id string) (*model.Element, bool) {
	parts := strings.Split(id, ".")
	if len(parts) == 0 {
		return nil, false
	}

	elem, ok := m.Model[parts[0]]
	if !ok {
		return nil, false
	}

	// Navigate through child elements
	current := &elem
	for _, part := range parts[1:] {
		child, ok := current.Children[part]
		if !ok {
			return nil, false
		}
		current = &child
	}

	return current, true
}
