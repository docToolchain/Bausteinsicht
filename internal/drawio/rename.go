package drawio

import (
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
func (p *Page) NormalizeCellIDs() int {
	root := p.Root()
	if root == nil {
		return 0
	}
	scope := strings.TrimPrefix(p.ID(), "view-") + "--"

	// Every cell ID currently on the page, so a normalization never renames a
	// cell onto an ID another cell already occupies (which would create a
	// duplicate ID). Such a clash only arises when the same bausteinsicht_id is
	// carried by two cells — a duplicate the model should not contain — and is
	// reported elsewhere; here we simply leave the clashing cell untouched.
	existing := map[string]bool{}
	for _, el := range root.FindElements(".//*[@id]") {
		existing[el.SelectAttrValue("id", "")] = true
	}

	ids := map[string]string{} // old cell ID → new (convention) cell ID
	claimed := map[string]bool{}
	for _, obj := range root.SelectElements("object") {
		b := obj.SelectAttrValue("bausteinsicht_id", "")
		if b == "" {
			continue
		}
		cur := obj.SelectAttrValue("id", "")
		want := scope + b
		if cur != "" && cur != want && !existing[want] && !claimed[want] {
			ids[cur] = want
			claimed[want] = true
		}
	}
	renamed := len(ids)
	if renamed == 0 {
		return 0
	}
	followSubCells(root, ids)
	renameConnectorCells(root, ids)
	applyCellIDs(root, ids)
	return renamed
}

func (p *Page) renameElement(oldID, newID string) int {
	root := p.Root()
	if root == nil {
		return 0
	}
	ids := map[string]string{} // old cell ID → new cell ID
	renamed := renameElementCells(root, oldID, newID, strings.TrimPrefix(p.ID(), "view-")+"--", ids)
	followSubCells(root, ids)
	renameConnectorCells(root, ids)
	applyCellIDs(root, ids)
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
			parent := el.SelectAttrValue("parent", "")
			if id == "" || ids[id] != "" || ids[parent] == "" || !strings.Contains(id, parent) {
				continue
			}
			ids[id] = strings.Replace(id, parent, ids[parent], 1)
			changed = true
		}
	}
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
