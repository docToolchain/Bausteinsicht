package sync

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/beevik/etree"
	"github.com/docToolchain/Bausteinsicht/internal/drawio"
	"github.com/docToolchain/Bausteinsicht/internal/model"
)

const (
	navBackPrefix = "nav-back-"
)

// ChangeType classifies a change.
type ChangeType int

const (
	Added    ChangeType = iota
	Modified            // nolint:deadcode
	Deleted
)

// ElementChange represents a change to a single element.
type ElementChange struct {
	ID       string
	Type     ChangeType
	Field    string // "title", "description", "technology", "" for add/delete
	OldValue string
	NewValue string // for an element added in draw.io: its title
	Kind     string // for an element added in draw.io: its bausteinsicht_kind, if any
}

// RelationshipChange represents a change to a relationship.
type RelationshipChange struct {
	From     string
	To       string
	Index    int // relationship array index for disambiguation
	Type     ChangeType
	Field    string // "label", "" for add/delete
	OldValue string
	NewValue string
	Kind     string // relationship kind key into Specification.Relationships, for style lookup (e.g. dashed)
	PageID   string // draw.io page name (page.Name()) where this relationship exists (for debugging/warnings)
}

// ChangeSet contains all detected changes from both sides.
type ChangeSet struct {
	ModelElementChanges       []ElementChange
	ModelRelationshipChanges  []RelationshipChange
	DrawioElementChanges      []ElementChange
	DrawioRelationshipChanges []RelationshipChange
	Conflicts                 []Conflict
	// Warnings are findings of the detection that the user should see, for
	// example an element that was edited differently on several pages (#684).
	Warnings []string
}

// drawioElemSnapshot holds extracted data from a draw.io element.
type drawioElemSnapshot struct {
	title       string
	technology  string
	techInBoth  bool // The cell has both technology text and a technology attribute.
	description string
	kind        string
}

// presence pairs a value with whether it was actually found on the side
// being compared — the three-way (model / draw.io / last-sync) comparison
// functions below always receive a state value together with its presence
// flag, never independently, so bundling them cuts one parameter per side.
type presence[T any] struct {
	value T
	found bool
}

// elemScanContext bundles the change-set and the last-sync-state
// environment threaded unchanged through the per-element comparison calls.
type elemScanContext struct {
	cs           *ChangeSet
	lastState    *SyncState
	visibleElems map[string]bool
	newPageOnly  map[string]bool
}

// relScanContext is elemScanContext's relationship-side counterpart.
type relScanContext struct {
	cs          *ChangeSet
	modelRels   map[string]RelationshipState
	drawioRels  map[string]RelationshipState
	lastRels    map[string]RelationshipState
	visibleRels map[string]bool
}

// relKey returns a canonical key for a relationship.
// The index disambiguates multiple relationships between the same pair.
func relKey(from, to string, index int) string {
	return fmt.Sprintf("%s:%s:%d", from, to, index)
}

// computeVisibleElements returns the set of element IDs that should be visible
// across all views. If the model has no views, returns nil (meaning ALL elements
// are visible on the single page).
func computeVisibleElements(m *model.BausteinsichtModel) map[string]bool {
	if len(m.Views) == 0 {
		return nil // all elements visible
	}
	visible := make(map[string]bool)
	for _, view := range m.Views {
		v := view
		resolved, err := model.ResolveView(m, &v)
		if err != nil {
			continue
		}
		for _, id := range resolved {
			visible[id] = true
		}
		// The scope element itself is also visible (rendered as boundary).
		if view.Scope != "" {
			visible[view.Scope] = true
		}
	}
	return visible
}

// computeVisibleRelationships returns the set of relationship keys (from relKey)
// that should have a connector on at least one view page. A relationship is
// visible if both endpoints (or a lifted ancestor of each) are present on the
// same view's resolved element set.
// If the model has no views, returns nil (meaning ALL relationships are visible).
// This prevents reverse sync from treating connectors removed by view filter
// changes as user deletions (#167).
func computeVisibleRelationships(m *model.BausteinsichtModel) map[string]bool {
	if len(m.Views) == 0 {
		return nil // all relationships visible
	}

	// Resolve each view's element set.
	type viewSet struct {
		elems map[string]bool
		scope string
	}
	var views []viewSet
	for _, view := range m.Views {
		v := view
		resolved, err := model.ResolveView(m, &v)
		if err != nil {
			continue
		}
		elemSet := make(map[string]bool, len(resolved)+1)
		for _, id := range resolved {
			elemSet[id] = true
		}
		if view.Scope != "" {
			elemSet[view.Scope] = true
		}
		views = append(views, viewSet{elems: elemSet, scope: view.Scope})
	}

	visible := make(map[string]bool)
	for i, r := range m.Relationships {
		for _, vs := range views {
			// Use the rule that decides whether forward sync draws a connector
			// on this page (lifting, self-loops, connectors onto or from the
			// scope boundary), so a relationship counts as visible only if a
			// connector is expected. Otherwise reverse sync reads the missing
			// connector as a user deletion and removes the relationship from
			// the model (#167, #736).
			from, to, ok := liftModelRelationshipEndpoints(r, vs.elems, vs.scope)
			if ok && from != to {
				visible[relKey(r.From, r.To, i)] = true
				break // found on at least one view
			}
		}
	}
	return visible
}

// computeNewPageOnlyElements returns the set of element IDs that are visible
// exclusively on newly created view pages (not on any pre-existing page).
// Elements on new pages should not be treated as "deleted from draw.io" because
// they simply haven't been forward-synced to those pages yet (#184, #188, #189).
func computeNewPageOnlyElements(m *model.BausteinsichtModel, newPageIDs map[string]bool) map[string]bool {
	if len(newPageIDs) == 0 || len(m.Views) == 0 {
		return nil
	}

	// Compute elements visible on existing (non-new) pages.
	existingPageElems := make(map[string]bool)
	for viewID, view := range m.Views {
		pageID := "view-" + viewID
		if newPageIDs[pageID] {
			continue // Skip new pages.
		}
		v := view
		resolved, _ := model.ResolveView(m, &v)
		for _, id := range resolved {
			existingPageElems[id] = true
		}
		if view.Scope != "" {
			existingPageElems[view.Scope] = true
		}
	}

	// Find elements that are visible but ONLY on new pages.
	allVisible := computeVisibleElements(m)
	if allVisible == nil {
		return nil
	}
	newOnly := make(map[string]bool)
	for id := range allVisible {
		if !existingPageElems[id] {
			newOnly[id] = true
		}
	}
	return newOnly
}

// DetectChanges performs a three-way diff between the model, draw.io document,
// and the last known sync state.
// newPageIDs is the set of page IDs that were just created (not yet populated
// by forward sync). Elements expected only on new pages are excluded from
// draw.io-side deletion detection (#184, #188, #189).
func DetectChanges(m *model.BausteinsichtModel, doc *drawio.Document, lastState *SyncState, newPageIDs map[string]bool) *ChangeSet {
	cs := &ChangeSet{}

	flatModel, _ := model.FlattenElements(m)
	drawioElems := extractDrawioElements(doc, lastState, cs)
	visibleElems := computeVisibleElements(m)
	newPageOnly := computeNewPageOnlyElements(m, newPageIDs)
	detectElementChanges(cs, flatModel, drawioElems, lastState, visibleElems, newPageOnly)
	detectCrossViewInconsistencies(cs, doc, flatModel, lastState)
	detectUnmanagedDrawioElements(cs, doc)

	modelRels := buildModelRelMap(m)
	lastRels := make(map[string]RelationshipState, len(lastState.Relationships))
	for _, r := range lastState.Relationships {
		lastRels[relKey(r.From, r.To, r.Index)] = r
	}
	drawioRels := extractDrawioRelationshipsFor(doc, lastRels, cs)
	visibleRels := computeVisibleRelationships(m)
	detectRelationshipChanges(cs, modelRels, drawioRels, lastState, visibleRels)

	return cs
}

// pageSnapshot is the data of an element as one draw.io page shows it.
type pageSnapshot struct {
	page        string
	snap        drawioElemSnapshot
	missingTech bool
}

// onPage reports whether snaps already has the element of the page named page.
func onPage(snaps []pageSnapshot, page string) bool {
	for _, ps := range snaps {
		if ps.page == page {
			return true
		}
	}
	return false
}

// extractDrawioElements gathers element data from all pages in the document.
// An element drawn on several pages (a container, an element in several views)
// can be edited on any of them: the first page whose values differ from the
// last-synced state is the edit, and it wins over pages that still show the old
// values. If other pages were edited differently, the first edited page wins and
// cs gets a warning that names the ignored values (#684).
// It reads from child text sub-cells first, falling back to HTML label parsing
// for backward compatibility with older draw.io files.
func extractDrawioElements(doc *drawio.Document, state *SyncState, cs *ChangeSet) map[string]drawioElemSnapshot {
	last := state.Elements
	byID, order := collectPageSnapshots(doc, last)
	result := make(map[string]drawioElemSnapshot, len(byID))
	for _, id := range order {
		preserveBoundaryTechnology(id, byID[id], state, doc.SourceHash(), cs)
		result[id] = chooseElementSnapshot(id, byID[id], last, cs)
	}
	return result
}

// collectPageSnapshots reads every element cell of every page: what each page
// shows of every element, and the IDs in the order in which they were first seen.
func collectPageSnapshots(doc *drawio.Document, last map[string]ElementState) (byID map[string][]pageSnapshot, order []string) {
	byID = make(map[string][]pageSnapshot)
	for _, page := range doc.Pages() {
		for _, obj := range page.FindAllElements() {
			id := obj.SelectAttrValue(attrBausteinsichtID, "")
			if id == "" {
				continue
			}
			if _, seen := byID[id]; !seen {
				order = append(order, id)
			}
			// A duplicate bausteinsicht_id on the same page (a copy-paste) is not
			// another view of the element: keep the first occurrence (#213).
			if onPage(byID[id], page.Name()) {
				continue
			}
			previous := last[id]
			snap := snapshotOfElementCell(page, obj, previous.Technology)
			// A preview must not win over an edit on another page (#874).
			// Keep the raw cell for forward reconciliation to repair the tooltip.
			if full := previous.Description; drawio.IsTruncatedDescription(snap.description, full) {
				snap.description = full
			}
			byID[id] = append(byID[id], pageSnapshot{
				page: page.Name(), snap: snap,
				missingTech: previous.Technology != "" && snap.technology == "" &&
					obj.SelectAttr(fieldTechnology) == nil && obj.SelectAttrValue("label", "") == "",
			})
		}
	}
	return byID, order
}

// snapshotOfElementCell reads the title, technology, description and kind that a
// cell shows.
func snapshotOfElementCell(page *drawio.Page, obj *etree.Element, previousTech string) drawioElemSnapshot {
	// ReadElementFields checks for child text sub-cells first,
	// then falls back to ParseLabel for backward compat.
	title, technology, labelDesc := page.ReadElementFields(obj)
	kind := obj.SelectAttrValue("bausteinsicht_kind", "")
	// A boundary also exposes technology in the data panel. An unchanged
	// label must not hide an edit there (#874). Keep label edits intact.
	attr := obj.SelectAttr(fieldTechnology)
	techInBoth := technology != "" && attr != nil
	if attr != nil && (technology == "" || (strings.HasSuffix(kind, "_boundary") && technology == previousTech)) {
		technology = attr.Value
	}
	description := obj.SelectAttrValue("tooltip", "")
	if description == "" {
		description = labelDesc
	}
	return drawioElemSnapshot{
		title:       title,
		technology:  technology,
		techInBoth:  techInBoth,
		description: description,
		kind:        kind,
	}
}

// Old sync could save a boundary preview and leave an ordinary view
// without technology (#874). The same cells can result from deleting the
// ordinary attribute by hand. On a changed diagram, a surviving boundary
// copy takes precedence only if its other copy is missing too.
func preserveBoundaryTechnology(id string, snaps []pageSnapshot, state *SyncState, sourceHash string, cs *ChangeSet) {
	last := state.Elements[id]
	if last.Technology == "" || !drawio.LooksLikeLabelPreview(last.Description) {
		return
	}
	known := sourceHash != "" && state.DrawioHash != ""
	changed := known && sourceHash != state.DrawioHash
	if !slices.ContainsFunc(snaps, func(ps pageSnapshot) bool {
		s := ps.snap
		return s.kind == last.Kind+"_boundary" && s.technology == last.Technology &&
			s.description == last.Description && (!changed || !s.techInBoth)
	}) {
		return
	}
	for i, ps := range snaps {
		if !ps.missingTech || ps.snap.kind != last.Kind || ps.snap.description != last.Description {
			continue
		}
		if !known {
			cs.Warnings = append(cs.Warnings, fmt.Sprintf(
				"Technology conflict for %q: diagram hash unavailable, treating missing technology on page %q as a deletion", id, ps.page))
			return
		}
		if changed {
			cs.Warnings = append(cs.Warnings, fmt.Sprintf(
				"Technology conflict for %q: keeping %q from the remaining boundary copy despite missing technology on page %q",
				id, last.Technology, ps.page))
		}
		snaps[i].snap.technology = last.Technology
	}
}

// chooseElementSnapshot picks the values of an element that its pages show: the
// first page whose values differ from the last-synced ones is the edit (a second,
// different edit is reported in cs), otherwise the first page.
func chooseElementSnapshot(id string, snaps []pageSnapshot, last map[string]ElementState, cs *ChangeSet) drawioElemSnapshot {
	chosen := snaps[0]
	lastElem, ok := last[id]
	if !ok {
		return chosen.snap
	}
	var edited []pageSnapshot
	for _, ps := range snaps {
		if ps.snap.title != lastElem.Title || ps.snap.description != lastElem.Description || ps.snap.technology != lastElem.Technology {
			edited = append(edited, ps)
		}
	}
	if len(edited) == 0 {
		return chosen.snap
	}
	chosen = edited[0]
	for _, other := range edited[1:] {
		if other.snap.title != chosen.snap.title || other.snap.description != chosen.snap.description || other.snap.technology != chosen.snap.technology {
			cs.Warnings = append(cs.Warnings, fmt.Sprintf(
				"Element %q was edited differently on several pages: using the values from page %q, ignoring title %q, description %q, technology %q from page %q",
				id, chosen.page, other.snap.title, other.snap.description, other.snap.technology, other.page))
		}
	}
	return chosen.snap
}

// detectUnmanagedDrawioElements finds shapes in draw.io that have no
// bausteinsicht_id attribute and emits Added element changes for them.
// This allows reverse sync to import new elements drawn by the user (#196).
func detectUnmanagedDrawioElements(cs *ChangeSet, doc *drawio.Document) {
	for _, page := range doc.Pages() {
		root := page.Root()
		if root == nil {
			continue
		}
		for _, obj := range root.SelectElements("object") {
			title, id, ok := unmanagedDrawioElementTitle(page, obj)
			if !ok {
				continue
			}
			cs.DrawioElementChanges = append(cs.DrawioElementChanges, ElementChange{
				ID:       id,
				Type:     Added,
				NewValue: title,
			})
		}
	}
}

// unmanagedDrawioElementTitle returns the title and sanitized ID for obj if
// it is an unmanaged (no bausteinsicht_id) vertex representing a
// user-created element forward sync hasn't seen before — as opposed to
// non-model elements forward sync itself creates (back-nav button,
// metadata/legend boxes, doc-link icons), which are skipped by ID prefix.
func unmanagedDrawioElementTitle(page *drawio.Page, obj *etree.Element) (title, id string, ok bool) {
	if obj.SelectAttrValue(attrBausteinsichtID, "") != "" {
		return "", "", false // managed element, already handled
	}
	// Skip non-model elements created by forward sync.
	objID := obj.SelectAttrValue("id", "")
	if strings.HasPrefix(objID, navBackPrefix) ||
		strings.HasPrefix(objID, metadataPrefix) ||
		strings.HasPrefix(objID, legendPrefix) ||
		strings.HasPrefix(objID, docLinkPrefix) {
		return "", "", false
	}
	// Check that it wraps a vertex cell (not a connector).
	cell := obj.SelectElement("mxCell")
	if cell == nil || cell.SelectAttrValue("vertex", "") != "1" {
		return "", "", false
	}
	// Try sub-cell reading first, then HTML label.
	title, _, _ = page.ReadElementFields(obj)
	if title == "" {
		label := obj.SelectAttrValue(fieldLabel, "")
		if label == "" {
			return "", "", false
		}
		title, _, _ = drawio.ParseLabel(label)
	}
	id = sanitizeID(title)
	if id == "" {
		return "", "", false
	}
	return title, id, true
}

// sanitizeID converts a title to a lowercase, hyphen-separated ID suitable
// for use as a model element key. Strips dots, slashes, and backslashes to
// prevent IDs that interfere with dot-notation hierarchy (SEC-013).
func sanitizeID(title string) string {
	title = strings.TrimSpace(title)
	title = strings.ToLower(title)
	title = strings.ReplaceAll(title, " ", "-")
	title = strings.NewReplacer(".", "", "/", "", "\\", "").Replace(title)
	return title
}

// stripScopedPrefix removes the view prefix from a scoped cell ID.
// Scoped cell IDs have the format "viewID--elemID" where "--" is the separator.
// If the ID does not contain "--", it is returned unchanged (legacy documents).
func stripScopedPrefix(cellID string) string {
	if idx := strings.Index(cellID, "--"); idx >= 0 {
		return cellID[idx+2:]
	}
	return cellID
}

// resolveCellID maps a draw.io cell ID to a canonical element ID using the
// cellToElem lookup table. If the cell ID is not in the table (e.g., because
// the element was deleted), it falls back to stripping the scoped view prefix.
func resolveCellID(cellID string, cellToElem map[string]string) string {
	if elemID, ok := cellToElem[cellID]; ok {
		return elemID
	}
	return stripScopedPrefix(cellID)
}

// buildCellIDToElemID builds a mapping from draw.io cell IDs to bausteinsicht
// element IDs. When views are used, cell IDs are scoped (e.g., "context--customer")
// while element IDs are un-scoped (e.g., "customer").
func buildCellIDToElemID(doc *drawio.Document) map[string]string {
	m := make(map[string]string)
	for _, page := range doc.Pages() {
		mapManagedElementsOnPage(page, m)
		mapUnmanagedElementsOnPage(page, m)
	}
	return m
}

// mapManagedElementsOnPage maps each bausteinsicht-managed element's cell ID
// to its element ID.
func mapManagedElementsOnPage(page *drawio.Page, m map[string]string) {
	for _, obj := range page.FindAllElements() {
		elemID := obj.SelectAttrValue(attrBausteinsichtID, "")
		cellID := obj.SelectAttrValue("id", "")
		if elemID != "" && cellID != "" {
			m[cellID] = elemID
		}
	}
}

// mapUnmanagedElementsOnPage maps unmanaged elements (no bausteinsicht_id)
// to their sanitized label-based IDs so that connectors targeting them
// resolve correctly during reverse sync (#211).
func mapUnmanagedElementsOnPage(page *drawio.Page, m map[string]string) {
	root := page.Root()
	if root == nil {
		return
	}
	for _, obj := range root.SelectElements("object") {
		if cellID, id, ok := unmanagedElementID(obj); ok {
			m[cellID] = id
		}
	}
}

// unmanagedElementID returns the sanitized label-based ID for obj if it is
// an unmanaged (no bausteinsicht_id) vertex with a usable label — used so
// connectors targeting unmanaged elements resolve correctly during reverse
// sync (#211).
func unmanagedElementID(obj *etree.Element) (cellID, id string, ok bool) {
	if obj.SelectAttrValue(attrBausteinsichtID, "") != "" {
		return "", "", false
	}
	cellID = obj.SelectAttrValue("id", "")
	if cellID == "" {
		return "", "", false
	}
	if strings.HasPrefix(cellID, navBackPrefix) || strings.HasPrefix(cellID, docLinkPrefix) {
		return "", "", false
	}
	cell := obj.SelectElement("mxCell")
	if cell == nil || cell.SelectAttrValue("vertex", "") != "1" {
		return "", "", false
	}
	label := obj.SelectAttrValue(fieldLabel, "")
	if label == "" {
		return "", "", false
	}
	title, _, _ := drawio.ParseLabel(label)
	id = sanitizeID(title)
	if id == "" {
		return "", "", false
	}
	return cellID, id, true
}

// extractDrawioRelationships gathers connector data from all pages.
// Connector source/target cell IDs are resolved to element IDs using the
// bausteinsicht_id attributes of referenced elements.
// Lifted connectors (where an endpoint was lifted to a parent because the
// original target is not visible on a view) are excluded to avoid phantom
// reverse changes.
func extractDrawioRelationships(doc *drawio.Document) map[string]RelationshipState {
	return extractDrawioRelationshipsFor(doc, nil, nil)
}

// extractDrawioRelationshipsFor is extractDrawioRelationships with the
// last-synced relationships: a connector drawn on several pages can be relabelled
// on any of them, so the first page whose label differs from the last-synced
// label is the edit and wins over pages that still show the old one (#684). A
// second, different edit is reported in cs.Warnings. last and cs may be nil.
func extractDrawioRelationshipsFor(doc *drawio.Document, last map[string]RelationshipState, cs *ChangeSet) map[string]RelationshipState {
	cellToElem := buildCellIDToElemID(doc)
	edited := make(map[string]bool) // keys whose label comes from an edited page
	result := make(map[string]RelationshipState)
	for _, page := range doc.Pages() {
		pageID := page.Name()
		for _, cell := range page.FindAllConnectors() {
			from, to, ok := connectorEndpoints(cell, cellToElem)
			if !ok {
				continue
			}
			// Extract the relationship index from the connector ID.
			index := parseConnectorIndex(cell.SelectAttrValue("id", ""))
			key := relKey(from, to, index)
			label := drawio.CellText(cell)
			lastRel, inLast := last[key]
			isEdit := inLast && label != lastRel.Label
			existing, exists := result[key]
			if !exists {
				result[key] = RelationshipState{From: from, To: to, Index: index, Label: label, PageIDs: []string{pageID}}
				edited[key] = isEdit
				continue
			}
			// The relationship exists on another page: append this page to the list
			// (page names, used later in warnings).
			existing.PageIDs = append(existing.PageIDs, pageID)
			switch {
			case isEdit && !edited[key]:
				existing.Label = label
				edited[key] = true
			case isEdit && edited[key] && label != existing.Label && cs != nil:
				cs.Warnings = append(cs.Warnings, fmt.Sprintf(
					"Relationship %q->%q was relabelled differently on several pages: using %q, ignoring %q from page %q",
					from, to, existing.Label, label, pageID))
			}
			result[key] = existing
		}
	}
	return result
}

// connectorEndpoints resolves the source and target cell IDs of a connector to
// element IDs. ok is false for a connector with a missing endpoint and for one
// that is a navigation button or a doc-link icon (#205).
func connectorEndpoints(cell *etree.Element, cellToElem map[string]string) (from, to string, ok bool) {
	fromCell := cell.SelectAttrValue("source", "")
	toCell := cell.SelectAttrValue("target", "")
	if fromCell == "" || toCell == "" {
		return "", "", false
	}
	// Resolve scoped cell IDs to element IDs.
	// Fall back to stripping the view prefix from scoped cell IDs
	// (e.g., "components--onlineshop.db" → "onlineshop.db") when
	// the element was deleted and is no longer in cellToElem (#166).
	// For legacy (non-view) documents the raw cell ID is used as-is.
	from = resolveCellID(fromCell, cellToElem)
	to = resolveCellID(toCell, cellToElem)
	if strings.HasPrefix(from, navBackPrefix) || strings.HasPrefix(to, navBackPrefix) ||
		strings.HasPrefix(from, docLinkPrefix) || strings.HasPrefix(to, docLinkPrefix) {
		return "", "", false
	}
	return from, to, true
}

// parseConnectorIndex extracts the index from a connector ID of the form
// "rel-<from>-<to>-<index>". Returns 0 if the ID does not contain an index
// (backward compatibility with old connector IDs "rel-<from>-<to>").
func parseConnectorIndex(id string) int {
	if !strings.HasPrefix(id, "rel-") {
		return 0
	}
	// The index is the last segment after the last '-'.
	lastDash := strings.LastIndex(id, "-")
	if lastDash < 0 {
		return 0
	}
	indexStr := id[lastDash+1:]
	var index int
	if _, err := fmt.Sscanf(indexStr, "%d", &index); err != nil {
		return 0
	}
	return index
}

// buildModelRelMap converts model relationships to a map keyed by relKey.
func buildModelRelMap(m *model.BausteinsichtModel) map[string]RelationshipState {
	modelRels := make(map[string]RelationshipState, len(m.Relationships))
	for i, r := range m.Relationships {
		modelRels[relKey(r.From, r.To, i)] = RelationshipState{
			From:  r.From,
			To:    r.To,
			Index: i,
			Label: r.Label,
			Kind:  r.Kind,
		}
	}
	return modelRels
}

// detectElementChanges performs three-way comparison for elements.
// visibleElems is the set of element IDs visible across all views. If nil,
// all elements are considered visible (no views defined).
// newPageOnly is the set of elements visible ONLY on newly created pages
// (not yet populated by forward sync). These are excluded from draw.io-side
// deletion detection (#184, #188, #189).
func detectElementChanges(
	cs *ChangeSet,
	flatModel map[string]*model.Element,
	drawioElems map[string]drawioElemSnapshot,
	lastState *SyncState,
	visibleElems, newPageOnly map[string]bool,
) {
	allIDsMap := unionElementIDs(flatModel, drawioElems, lastState)
	allIDs := make([]string, 0, len(allIDsMap))
	for id := range allIDsMap {
		allIDs = append(allIDs, id)
	}
	sort.Strings(allIDs)

	for _, id := range allIDs {
		detectElementChangeForID(cs, id, flatModel, drawioElems, lastState, visibleElems, newPageOnly)
	}
}

// detectElementChangeForID performs the three-way comparison (model /
// draw.io / last-sync state) for a single element ID and appends the
// resulting changes and conflicts to cs.
func detectElementChangeForID(
	cs *ChangeSet,
	id string,
	flatModel map[string]*model.Element,
	drawioElems map[string]drawioElemSnapshot,
	lastState *SyncState,
	visibleElems, newPageOnly map[string]bool,
) {
	me, inModel := flatModel[id]
	de, inDrawio := drawioElems[id]
	lastElem, inLast := lastState.Elements[id]

	detectModelElementChange(cs, id, me, inModel, lastElem, inLast)
	detectDrawioElementChange(
		elemScanContext{cs: cs, lastState: lastState, visibleElems: visibleElems, newPageOnly: newPageOnly},
		id,
		presence[drawioElemSnapshot]{value: de, found: inDrawio},
		presence[ElementState]{value: lastElem, found: inLast},
	)

	// Conflicts: both sides modified the same field
	if inModel && inDrawio && inLast {
		checkElemConflict(cs, id, fieldTitle, lastElem.Title, me.Title, de.title)
		checkElemConflict(cs, id, fieldDescription, lastElem.Description, me.Description, de.description)
		checkElemConflict(cs, id, fieldTechnology, lastElem.Technology, me.Technology, de.technology)
		// Note: kind conflicts are not checked because kind is
		// model-authoritative and draw.io boundary kinds are derived.
	}
}

// detectModelElementChange appends the model-side ElementChange for a single
// element, comparing against last-sync state.
func detectModelElementChange(cs *ChangeSet, id string, me *model.Element, inModel bool, lastElem ElementState, inLast bool) {
	switch {
	case inModel && !inLast:
		cs.ModelElementChanges = append(cs.ModelElementChanges, ElementChange{ID: id, Type: Added})
	case !inModel && inLast:
		cs.ModelElementChanges = append(cs.ModelElementChanges, ElementChange{ID: id, Type: Deleted})
	case inModel && inLast:
		appendIfChanged(id, fieldTitle, lastElem.Title, me.Title, &cs.ModelElementChanges)
		appendIfChanged(id, fieldDescription, lastElem.Description, me.Description, &cs.ModelElementChanges)
		appendIfChanged(id, fieldTechnology, lastElem.Technology, me.Technology, &cs.ModelElementChanges)
		appendIfChanged(id, "kind", lastElem.Kind, me.Kind, &cs.ModelElementChanges)
		appendIfChanged(id, "link", lastElem.Link, me.Link, &cs.ModelElementChanges)
	}
}

// detectDrawioElementChange appends the draw.io-side ElementChange for a
// single element, comparing against last-sync state.
func detectDrawioElementChange(ctx elemScanContext, id string, drawio presence[drawioElemSnapshot], last presence[ElementState]) {
	de, inDrawio := drawio.value, drawio.found
	lastElem, inLast := last.value, last.found
	switch {
	case inDrawio && !inLast:
		ctx.cs.DrawioElementChanges = append(ctx.cs.DrawioElementChanges,
			ElementChange{ID: id, Type: Added, NewValue: de.title, Kind: de.kind})
	case !inDrawio && inLast:
		appendDrawioDeletionIfVisible(ctx.cs, id, ctx.lastState, ctx.visibleElems, ctx.newPageOnly)
	case inDrawio && inLast:
		appendIfChanged(id, fieldTitle, lastElem.Title, de.title, &ctx.cs.DrawioElementChanges)
		appendIfChanged(id, fieldDescription, lastElem.Description, de.description, &ctx.cs.DrawioElementChanges)
		appendIfChanged(id, fieldTechnology, lastElem.Technology, de.technology, &ctx.cs.DrawioElementChanges)
		// Note: kind is not compared on the draw.io side because scope
		// boundary elements have a derived kind (e.g. "system_boundary")
		// that legitimately differs from the model kind ("system").
	}
}

// appendDrawioDeletionIfVisible appends a Deleted DrawioElementChange for id
// unless its absence from draw.io is expected rather than a real deletion.
func appendDrawioDeletionIfVisible(cs *ChangeSet, id string, lastState *SyncState, visibleElems, newPageOnly map[string]bool) {
	// Only treat as deleted if the element should be visible on at least one
	// view page. Elements not in any view's resolved set are simply filtered
	// out and their absence from draw.io is expected, not a deletion. (#108, #118)
	if visibleElems != nil && !visibleElems[id] {
		return
	}
	// Skip elements that are only expected on newly created pages — those
	// pages haven't been populated by forward sync yet (#184, #188, #189).
	if newPageOnly != nil && newPageOnly[id] {
		return
	}
	// Skip elements that were never rendered to a draw.io page.
	// When RenderedElements is available (state from v2+), an element
	// absent from draw.io but not in RenderedElements was never on any
	// page — it was filtered by views. Forward sync will create it now
	// that views include it. (#240)
	// When RenderedElements is nil (old state files), fall back to
	// treating all elements as rendered (preserving old behavior).
	if lastState.RenderedElements != nil && !lastState.RenderedElements[id] {
		return
	}
	cs.DrawioElementChanges = append(cs.DrawioElementChanges, ElementChange{ID: id, Type: Deleted})
}

// unionElementIDs returns the union of IDs across all three sources.
func unionElementIDs(
	flatModel map[string]*model.Element,
	drawioElems map[string]drawioElemSnapshot,
	lastState *SyncState,
) map[string]struct{} {
	all := make(map[string]struct{})
	for id := range flatModel {
		all[id] = struct{}{}
	}
	for id := range lastState.Elements {
		all[id] = struct{}{}
	}
	for id := range drawioElems {
		all[id] = struct{}{}
	}
	return all
}

// detectCrossViewInconsistencies scans ALL pages in the draw.io document
// and emits forward changes when an element on any page shows a stale value
// that doesn't match the model, even though model and state agree.
// This handles the case where reverse sync updated one view but other views
// still show the old value (#236).
// fieldKey identifies a single (element, field) combo, used to track which
// cross-view field changes have already been emitted to avoid duplicates.
type fieldKey struct {
	id, field string
}

func detectCrossViewInconsistencies(
	cs *ChangeSet,
	doc *drawio.Document,
	flatModel map[string]*model.Element,
	lastState *SyncState,
) {
	emitted := buildEmittedFieldSet(cs)

	for _, page := range doc.Pages() {
		for _, obj := range page.FindAllElements() {
			reconcileElementFieldsAcrossViews(cs, obj, page, flatModel, lastState, emitted)
		}
	}
}

// buildEmittedFieldSet returns the (element, field) pairs already covered by
// a model-side change (already forward-synced) or a draw.io-side change
// (a legitimate user edit that should be reverse-synced, not overwritten by
// forward sync) in cs, so detectCrossViewInconsistencies doesn't also emit a
// stale-value change for them.
func buildEmittedFieldSet(cs *ChangeSet) map[fieldKey]bool {
	emitted := make(map[fieldKey]bool)
	for _, ch := range cs.ModelElementChanges {
		if ch.Field != "" {
			emitted[fieldKey{ch.ID, ch.Field}] = true
		}
	}
	for _, ch := range cs.DrawioElementChanges {
		if ch.Field != "" {
			emitted[fieldKey{ch.ID, ch.Field}] = true
		}
	}
	return emitted
}

// reconcileElementFieldsAcrossViews checks a single page element against the
// model and last-sync state, emitting a forward change for any field where
// model and state agree (no real model change) but this page's rendered
// value is stale — bringing all views up to date with the model.
func reconcileElementFieldsAcrossViews(
	cs *ChangeSet,
	obj *etree.Element,
	page *drawio.Page,
	flatModel map[string]*model.Element,
	lastState *SyncState,
	emitted map[fieldKey]bool,
) {
	id := obj.SelectAttrValue(attrBausteinsichtID, "")
	if id == "" {
		return
	}
	me, inModel := flatModel[id]
	if !inModel {
		return
	}
	lastElem, inLast := lastState.Elements[id]
	if !inLast {
		return
	}

	snap := snapshotOfElementCell(page, obj, lastElem.Technology)
	if snap.kind == lastElem.Kind+"_boundary" && snap.technology != lastElem.Technology {
		attr := obj.SelectAttrValue(fieldTechnology, lastElem.Technology)
		if attr != lastElem.Technology && attr != snap.technology {
			cs.Warnings = append(cs.Warnings, fmt.Sprintf(
				"Conflicting technology edits on boundary %q on page %q: using label %q, ignoring attribute %q",
				id, page.Name(), snap.technology, attr))
		}
	}
	emitStaleFieldChange(cs, emitted, id, fieldTitle, lastElem.Title, me.Title, snap.title)
	emitStaleFieldChange(cs, emitted, id, fieldDescription, lastElem.Description, me.Description, snap.description)
	emitStaleFieldChange(cs, emitted, id, fieldTechnology, lastElem.Technology, me.Technology, snap.technology)
}

// emitStaleFieldChange appends a Modified ElementChange for field if the
// model and last-sync state agree (no real model change occurred) but
// pageValue has drifted from the model, unless already covered by emitted.
func emitStaleFieldChange(cs *ChangeSet, emitted map[fieldKey]bool, id, field, lastValue, modelValue, pageValue string) {
	if modelValue != lastValue || pageValue == modelValue {
		return
	}
	fk := fieldKey{id, field}
	if emitted[fk] {
		return
	}
	emitted[fk] = true
	cs.ModelElementChanges = append(cs.ModelElementChanges, ElementChange{
		ID: id, Type: Modified, Field: field,
		OldValue: pageValue, NewValue: modelValue,
	})
}

// appendIfChanged adds a Modified ElementChange if newValue differs from lastValue.
func appendIfChanged(id, field, lastValue, newValue string, changes *[]ElementChange) {
	if newValue != lastValue {
		*changes = append(*changes, ElementChange{
			ID:       id,
			Type:     Modified,
			Field:    field,
			OldValue: lastValue,
			NewValue: newValue,
		})
	}
}

// checkElemConflict adds a Conflict when both model and draw.io changed the same field.
func checkElemConflict(cs *ChangeSet, id, field, last, modelVal, drawioVal string) {
	if modelVal != last && drawioVal != last {
		cs.Conflicts = append(cs.Conflicts, Conflict{
			ElementID:     id,
			Field:         field,
			ModelValue:    modelVal,
			DrawioValue:   drawioVal,
			LastSyncValue: last,
		})
	}
}

// detectRelationshipChanges performs three-way comparison for relationships.
// visibleRels is the set of relationship keys that should have a connector on
// at least one view page. If nil, all relationships are considered visible
// (no views defined). Used to prevent treating filter-removed connectors as
// user deletions (#167).
func detectRelationshipChanges(
	cs *ChangeSet,
	modelRels, drawioRels map[string]RelationshipState,
	lastState *SyncState,
	visibleRels map[string]bool,
) {
	lastRels := make(map[string]RelationshipState, len(lastState.Relationships))
	for _, r := range lastState.Relationships {
		lastRels[relKey(r.From, r.To, r.Index)] = r
	}

	allKeys := unionRelKeys(modelRels, drawioRels, lastRels)

	for k := range allKeys {
		detectRelationshipChangeForKey(cs, k, modelRels, drawioRels, lastRels, visibleRels)
	}
}

// detectRelationshipChangeForKey performs the three-way comparison (model /
// draw.io / last-sync state) for a single relationship key and appends the
// resulting changes to cs.
func detectRelationshipChangeForKey(
	cs *ChangeSet,
	k string,
	modelRels, drawioRels, lastRels map[string]RelationshipState,
	visibleRels map[string]bool,
) {
	mr, inModel := modelRels[k]
	dr, inDrawio := drawioRels[k]
	lr, inLast := lastRels[k]

	from, to, index := resolveRelFromTo(mr, lr, dr)

	detectModelRelationshipChange(cs, from, to, index,
		presence[RelationshipState]{value: mr, found: inModel},
		presence[RelationshipState]{value: lr, found: inLast},
	)
	detectDrawioRelationshipChange(
		relScanContext{cs: cs, modelRels: modelRels, drawioRels: drawioRels, lastRels: lastRels, visibleRels: visibleRels},
		k, from, to, index,
		presence[RelationshipState]{value: dr, found: inDrawio},
		presence[RelationshipState]{value: lr, found: inLast},
	)
}

// detectModelRelationshipChange appends the model-side RelationshipChange
// for a single relationship, comparing against last-sync state.
func detectModelRelationshipChange(cs *ChangeSet, from, to string, index int, model, last presence[RelationshipState]) {
	mr, inModel := model.value, model.found
	lr, inLast := last.value, last.found
	switch {
	case inModel && !inLast:
		cs.ModelRelationshipChanges = append(cs.ModelRelationshipChanges, RelationshipChange{
			From: from, To: to, Index: index, Type: Added, NewValue: mr.Label, Kind: mr.Kind,
		})
	case !inModel && inLast:
		cs.ModelRelationshipChanges = append(cs.ModelRelationshipChanges, RelationshipChange{
			From: from, To: to, Index: index, Type: Deleted,
		})
	case inModel && inLast && (mr.Label != lr.Label || mr.Kind != lr.Kind):
		cs.ModelRelationshipChanges = append(cs.ModelRelationshipChanges, RelationshipChange{
			From: from, To: to, Index: index, Type: Modified, Field: fieldLabel,
			OldValue: lr.Label, NewValue: mr.Label, Kind: mr.Kind,
		})
	}
}

// detectDrawioRelationshipChange appends the draw.io-side RelationshipChange
// for a single relationship, comparing against last-sync state.
func detectDrawioRelationshipChange(ctx relScanContext, k, from, to string, index int, drawio, last presence[RelationshipState]) {
	dr, inDrawio := drawio.value, drawio.found
	lr, inLast := last.value, last.found
	switch {
	case inDrawio && !inLast:
		appendAddedDrawioRelationship(ctx, from, to, index, dr)
	case !inDrawio && inLast:
		appendDeletedDrawioRelationship(ctx.cs, k, from, to, index, ctx.drawioRels, ctx.visibleRels)
	case inDrawio && inLast && dr.Label != lr.Label:
		ctx.cs.DrawioRelationshipChanges = append(ctx.cs.DrawioRelationshipChanges, RelationshipChange{
			From: from, To: to, Index: index, Type: Modified, Field: fieldLabel,
			OldValue: lr.Label, NewValue: dr.Label,
		})
	}
}

// appendAddedDrawioRelationship appends an Added DrawioRelationshipChange
// unless the connector is a lifted view of an existing model relationship
// (e.g. A→B.child becomes A→B via view endpoint lifting) — those must not
// be treated as new relationships. The same holds for the lifted connector of a
// relationship that was removed from the model since the last sync: it carries
// the index of that relationship, the model wins, and the forward pass removes
// the connector (#760).
func appendAddedDrawioRelationship(ctx relScanContext, from, to string, index int, dr RelationshipState) {
	cs := ctx.cs
	if isLiftedRelationship(from, to, ctx.modelRels) || liftsRemovedRelationship(ctx, from, to, index) {
		return
	}
	// Collect page IDs where this relationship exists.
	pageID := ""
	if len(dr.PageIDs) > 0 {
		pageID = dr.PageIDs[0]
	}
	cs.DrawioRelationshipChanges = append(cs.DrawioRelationshipChanges, RelationshipChange{
		From: from, To: to, Index: index, Type: Added, NewValue: dr.Label, PageID: pageID,
	})
}

// liftsRemovedRelationship reports whether the connector from→to with the given
// index is the lifted view of a relationship that the last sync knew under this
// index and that is gone from the model.
func liftsRemovedRelationship(ctx relScanContext, from, to string, index int) bool {
	for k, lr := range ctx.lastRels {
		if _, inModel := ctx.modelRels[k]; inModel || lr.Index != index {
			continue
		}
		if isLiftedRelationship(from, to, map[string]RelationshipState{k: lr}) {
			return true
		}
	}
	return false
}

// appendDeletedDrawioRelationship appends a Deleted DrawioRelationshipChange
// unless the relationship isn't expected to have a connector on any visible
// view (#167), or a lifted version of it still exists in draw.io (#223).
func appendDeletedDrawioRelationship(cs *ChangeSet, k, from, to string, index int, drawioRels map[string]RelationshipState, visibleRels map[string]bool) {
	// Only treat as deleted if the relationship should have a connector
	// on at least one view page. Relationships whose endpoints are not
	// visible on any view (due to filter changes) are simply absent from
	// draw.io — not user deletions. (#167)
	if visibleRels != nil && !visibleRels[k] {
		return
	}
	// Skip if a lifted version of this relationship exists in draw.io.
	// When a view lifts endpoints (e.g., cli→model.loader becomes
	// cli→model), the connector has different keys but still represents
	// this relationship. Without this check, the original relationship
	// would be incorrectly deleted (#223).
	if hasLiftedConnectorInDrawio(from, to, drawioRels) {
		return
	}
	cs.DrawioRelationshipChanges = append(cs.DrawioRelationshipChanges, RelationshipChange{
		From: from, To: to, Index: index, Type: Deleted,
	})
}

// unionRelKeys returns the union of relationship keys from all three sources.
func unionRelKeys(
	modelRels, drawioRels, lastRels map[string]RelationshipState,
) map[string]struct{} {
	all := make(map[string]struct{})
	for k := range modelRels {
		all[k] = struct{}{}
	}
	for k := range lastRels {
		all[k] = struct{}{}
	}
	for k := range drawioRels {
		all[k] = struct{}{}
	}
	return all
}

// isLiftedRelationship returns true if the relationship from→to is a "lifted"
// version of an existing model relationship. A relationship is lifted when a
// view shows a connector between parent elements because the original endpoint
// is not visible. For example, model has A→B.child but the view only shows A
// and B, so the connector is lifted to A→B.
func isLiftedRelationship(from, to string, modelRels map[string]RelationshipState) bool {
	// A self-referencing relationship (from == to) can never be a lifted
	// version of a child-to-child relationship, because lifting never
	// collapses two distinct endpoints into the same element (#212).
	if from == to {
		return false
	}
	for _, mr := range modelRels {
		// Same from, model to is more specific (to is ancestor of mr.To)
		if mr.From == from && mr.To != to && strings.HasPrefix(mr.To, to+".") {
			return true
		}
		// Same to, model from is more specific
		if mr.To == to && mr.From != from && strings.HasPrefix(mr.From, from+".") {
			return true
		}
		// Both endpoints lifted
		if mr.From != from && mr.To != to &&
			strings.HasPrefix(mr.From, from+".") && strings.HasPrefix(mr.To, to+".") {
			return true
		}
	}
	return false
}

// hasLiftedConnectorInDrawio returns true if a connector in drawioRels is a
// lifted version of the relationship from→to. This is the inverse of
// isLiftedRelationship: here we check if the drawio connector endpoints are
// ancestors of the model relationship endpoints.
// For example, model has cli→model.loader but drawio has cli→model (lifted).
func hasLiftedConnectorInDrawio(from, to string, drawioRels map[string]RelationshipState) bool {
	for _, dr := range drawioRels {
		fromMatch := dr.From == from || (dr.From != from && strings.HasPrefix(from, dr.From+"."))
		toMatch := dr.To == to || (dr.To != to && strings.HasPrefix(to, dr.To+"."))
		if fromMatch && toMatch && (dr.From != from || dr.To != to) {
			return true
		}
	}
	return false
}

// resolveRelFromTo returns the from/to/index from the first non-empty source.
func resolveRelFromTo(mr, lr, dr RelationshipState) (from, to string, index int) {
	from, to, index = mr.From, mr.To, mr.Index
	if from == "" {
		from, to, index = lr.From, lr.To, lr.Index
	}
	if from == "" {
		from, to, index = dr.From, dr.To, dr.Index
	}
	return from, to, index
}
