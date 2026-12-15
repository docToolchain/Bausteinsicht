package drawio

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/beevik/etree"
)

// RenameElement gives the cells of the element oldID, and of every element
// below it, the ID newID: the bausteinsicht_id attribute, the page-scoped cell
// IDs ("<view>--<id>"), the sub-cells and icons that hang on those cells, and
// the connectors that start or end at them, so that the next sync finds the
// cells under the new name and keeps their geometry and style (#686). It
// returns how many element cells it renamed.
func (d *Document) RenameElement(oldID, newID string) int {
	renamed := 0
	for _, page := range d.Pages() {
		renamed += page.renameElement(oldID, newID)
	}
	return renamed
}

// NormalizeCellIDs rewrites every element cell whose id does not follow the
// page-scoped "<view>--<bausteinsicht_id>" convention so that it does, and
// re-points the parent/source/target links and sub-cells that referenced the
// old id. A hand-drawn element carries draw.io's own random cell id (e.g.
// "x1"), so forward sync — which builds connector endpoints and parent refs
// from the convention — would otherwise emit dangling edges that reference a
// cell id that does not exist (#847). It returns how many cells it renamed.
func (p *Page) NormalizeCellIDs() (int, []string) {
	root := p.Root()
	if root == nil {
		return 0, nil
	}
	scope := strings.TrimPrefix(p.ID(), "view-") + "--"

	// Every cell ID currently on the page, mapped to the bausteinsicht_id of the
	// cell that holds it (empty for a cell that carries none), so a normalization
	// never renames a cell onto an ID another cell already occupies — which would
	// create a duplicate ID.
	occupantBID := map[string]string{}
	for _, el := range root.FindElements(".//*[@id]") {
		occupantBID[el.SelectAttrValue("id", "")] = el.SelectAttrValue("bausteinsicht_id", "")
	}

	ids := map[string]string{} // old cell ID → new (convention) cell ID
	claimed := map[string]bool{}
	var warnings []string
	for _, obj := range root.SelectElements("object") {
		b := obj.SelectAttrValue("bausteinsicht_id", "")
		if b == "" {
			continue
		}
		cur := obj.SelectAttrValue("id", "")
		want := scope + b
		if cur == "" || cur == want {
			continue
		}
		if occupant, taken := occupantBID[want]; taken || claimed[want] {
			// want is occupied. If the occupier carries the same bausteinsicht_id
			// it is a duplicate element — the model should not contain one and it
			// is reported elsewhere. Any other occupier (an unmanaged or
			// differently-named cell) silently blocked the drawn element and left
			// its edges dangling before this guard warned (#847 review); name it
			// so the user can rename or remove the occupying cell.
			if taken && occupant != b {
				warnings = append(warnings, fmt.Sprintf(
					"drawn element %q (bausteinsicht_id %q) cannot take its convention id %q: "+
						"another cell already uses that id; edges to this element will dangle "+
						"until that cell is renamed or removed", cur, b, want))
			}
			continue
		}
		ids[cur] = want
		claimed[want] = true
	}
	renamed := len(ids)
	if renamed == 0 {
		return 0, warnings
	}
	rewriteIDGraph(root, ids)
	return renamed, warnings
}

func (p *Page) renameElement(oldID, newID string) int {
	root := p.Root()
	if root == nil {
		return 0
	}
	ids := map[string]string{} // old cell ID → new cell ID
	renamed := renameElementCells(root, oldID, newID, strings.TrimPrefix(p.ID(), "view-")+"--", ids)
	rewriteIDGraph(root, ids)
	return renamed
}

// renameElementCells gives the element cells that carry oldID (or an ID below
// it) the new bausteinsicht_id, records their new scoped cell IDs in ids, and
// returns how many it renamed.
func renameElementCells(root *etree.Element, oldID, newID, scope string, ids map[string]string) int {
	renamed := 0
	for _, obj := range root.SelectElements("object") {
		b := obj.SelectAttrValue("bausteinsicht_id", "")
		if b != oldID && !strings.HasPrefix(b, oldID+".") {
			continue
		}
		nb := newID + b[len(oldID):]
		obj.CreateAttr("bausteinsicht_id", nb)
		renamed++
		if cell := obj.SelectAttrValue("id", ""); cell == scope+b {
			ids[cell] = scope + nb
		}
	}
	return renamed
}

// followSubCells gives the sub-cells and icons that hang on a renamed cell
// (parent) their new IDs, which carry the ID of the parent; it follows the
// parent links until nothing new is found.
func followSubCells(root *etree.Element, ids map[string]string) {
	for changed := true; changed; {
		changed = false
		for _, el := range cellsOf(root) {
			id := el.SelectAttrValue("id", "")
			parent := cellParent(el)
			if id == "" || ids[id] != "" || ids[parent] == "" || !strings.Contains(id, parent) {
				continue
			}
			ids[id] = strings.Replace(id, parent, ids[parent], 1)
			changed = true
		}
	}
}

// cellParent returns the mxGraph parent of a cell. A bare <mxCell> carries its
// own "parent" attribute; an <object> wrapper does not — its parent sits on the
// inner <mxCell>. Reading through to that inner parent lets followSubCells
// rename an <object> that hangs on a renamed cell (e.g. a doc-link icon whose
// inner mxCell has parent="x1"), whose id would otherwise keep the old cell id
// and leave the next sync to recreate a duplicate icon (#847).
func cellParent(el *etree.Element) string {
	if p := el.SelectAttrValue("parent", ""); p != "" {
		return p
	}
	if el.Tag == "object" {
		if cell := el.SelectElement("mxCell"); cell != nil {
			return cell.SelectAttrValue("parent", "")
		}
	}
	return ""
}

// rewriteIDGraph propagates the element-cell renames in ids to everything that
// hangs on them, then writes the new ids and links. followSubCells runs twice
// on purpose: first for the sub-cells and icons of the renamed element cells,
// then again after renameConnectorCells so the labels parented to a renamed
// connector (e.g. "<connector>-tech") move to the connector's new id too (#847).
func rewriteIDGraph(root *etree.Element, ids map[string]string) {
	followSubCells(root, ids)
	renameConnectorCells(root, ids)
	followSubCells(root, ids)
	applyCellIDs(root, ids)
}

// renameConnectorCells gives the connectors at renamed cells their new IDs
// (rel-<from>-<to>-<index>).
func renameConnectorCells(root *etree.Element, ids map[string]string) {
	for _, el := range cellsOf(root) {
		id := el.SelectAttrValue("id", "")
		src, tgt := el.SelectAttrValue("source", ""), el.SelectAttrValue("target", "")
		if el.SelectAttrValue("edge", "") == "1" && id != "" {
			if index, ok := connectorIndex(id, src, tgt); ok {
				ids[id] = ConnectorID(mapped(ids, src), mapped(ids, tgt), index)
			}
		}
	}
}

// applyCellIDs writes the new IDs and the links (parent, source, target) of
// every cell.
func applyCellIDs(root *etree.Element, ids map[string]string) {
	for _, el := range cellsOf(root) {
		if id := el.SelectAttrValue("id", ""); ids[id] != "" {
			el.CreateAttr("id", ids[id])
		}
		remapLinks(el, ids)
	}
	// A cell wrapped in an <object> has no ID of its own; its links move with
	// the cells above.
	for _, obj := range root.SelectElements("object") {
		for _, cell := range obj.SelectElements("mxCell") {
			remapLinks(cell, ids)
		}
	}
}

// remapLinks points the parent, source and target of a cell at the new IDs.
func remapLinks(el *etree.Element, ids map[string]string) {
	for _, attr := range []string{"parent", "source", "target"} {
		if v := el.SelectAttrValue(attr, ""); ids[v] != "" {
			el.CreateAttr(attr, ids[v])
		}
	}
}

// cellsOf returns the <object> and <mxCell> children of a page's root.
func cellsOf(root *etree.Element) []*etree.Element {
	var cells []*etree.Element
	for _, el := range root.ChildElements() {
		if el.Tag == "object" || el.Tag == "mxCell" {
			cells = append(cells, el)
		}
	}
	return cells
}

func mapped(ids map[string]string, id string) string {
	if n := ids[id]; n != "" {
		return n
	}
	return id
}

// connectorIndex reports whether id is the canonical ID of a connector from
// src to tgt ("rel-<src>-<tgt>-<index>") and returns the index.
func connectorIndex(id, src, tgt string) (int, bool) {
	prefix := "rel-" + src + "-" + tgt + "-"
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	index, err := strconv.Atoi(id[len(prefix):])
	return index, err == nil
}
