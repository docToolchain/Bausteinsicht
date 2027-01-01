// Package drawio handles reading and writing draw.io XML files.
package drawio

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"

	"github.com/beevik/etree"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// Document represents a draw.io file (mxfile).
type Document struct {
	tree       *etree.Document
	sourceHash string
}

// SourceHash is the SHA-256 of the bytes read by LoadDocument, before any
// page changes made by sync. A new in-memory document has no source hash.
func (d *Document) SourceHash() string { return d.sourceHash }

// Page represents a single page (diagram element) within a Document.
type Page struct {
	diagram *etree.Element
}

// LoadDocument parses a draw.io XML file from disk.
// It validates the document structure to prevent data loss from corrupt files.
func LoadDocument(path string) (*Document, error) {
	// Open the caller-selected input once, as etree.ReadFromFile does,
	// so the hash covers exactly the bytes passed to the parser.
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("LoadDocument %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	tree := etree.NewDocument()
	if _, err := tree.ReadFrom(io.TeeReader(f, h)); err != nil {
		return nil, fmt.Errorf("LoadDocument %q: %w", path, err)
	}

	// Validate document structure to prevent data loss from corrupt files.
	root := tree.Root()
	if root == nil || root.Tag != "mxfile" {
		return nil, fmt.Errorf("LoadDocument %q: not a valid draw.io file (missing <mxfile> root)", path)
	}
	diagrams := root.SelectElements("diagram")
	if len(diagrams) == 0 {
		return nil, fmt.Errorf("LoadDocument %q: not a valid draw.io file (no <diagram> elements)", path)
	}
	for _, d := range diagrams {
		model := d.FindElement("mxGraphModel")
		if model == nil {
			return nil, fmt.Errorf("LoadDocument %q: diagram %q missing <mxGraphModel>",
				path, d.SelectAttrValue("id", "?"))
		}
		if model.FindElement("root") == nil {
			return nil, fmt.Errorf("LoadDocument %q: diagram %q missing <root> element",
				path, d.SelectAttrValue("id", "?"))
		}
	}

	return &Document{tree: tree, sourceHash: fmt.Sprintf("sha256:%x", h.Sum(nil))}, nil
}

// SaveDocument writes a Document to disk using an atomic temp-file + rename.
// A diagram that is a symbolic link is updated in place, the link stays (#723); a
// diagram that is read-only is not replaced and the replacement keeps the mode of
// the file (#724).
func SaveDocument(path string, doc *Document) error {
	path, err := model.ResolveWriteTarget(path)
	if err != nil {
		return fmt.Errorf("SaveDocument resolve %s: %w", path, err)
	}
	doc.tree.Indent(2)

	var buf bytes.Buffer
	_, _ = doc.tree.WriteTo(&buf) // cannot fail: a bytes.Buffer takes every write
	if err := model.WriteFileAtomic(path, ".drawio-tmp-*", buf.Bytes()); err != nil {
		return fmt.Errorf("SaveDocument: %w", err)
	}
	return nil
}

// NewDocument creates an empty mxfile document.
func NewDocument() *Document {
	tree := etree.NewDocument()
	tree.CreateProcInst("xml", `version="1.0" encoding="UTF-8"`)
	mxfile := tree.CreateElement("mxfile")
	mxfile.CreateAttr("host", "bausteinsicht")
	mxfile.CreateAttr("compressed", "false")
	return &Document{tree: tree}
}

// Pages returns all pages in the document.
func (d *Document) Pages() []*Page {
	root := d.tree.Root()
	if root == nil {
		return nil
	}
	diagrams := root.SelectElements("diagram")
	pages := make([]*Page, len(diagrams))
	for i, el := range diagrams {
		pages[i] = &Page{diagram: el}
	}
	return pages
}

// GetPage returns the page with the given id, or nil if not found.
func (d *Document) GetPage(id string) *Page {
	root := d.tree.Root()
	if root == nil {
		return nil
	}
	for _, el := range root.SelectElements("diagram") {
		if el.SelectAttrValue("id", "") == id {
			return &Page{diagram: el}
		}
	}
	return nil
}

// AddPage adds a new page with the given id and name, initialised with base cells.
func (d *Document) AddPage(id, name string) *Page {
	root := d.tree.Root()
	if root == nil {
		root = d.tree.CreateElement("mxfile")
	}

	diagram := root.CreateElement("diagram")
	diagram.CreateAttr("id", id)
	diagram.CreateAttr("name", name)

	model := diagram.CreateElement("mxGraphModel")
	model.CreateAttr("dx", "1422")
	model.CreateAttr("dy", "794")
	model.CreateAttr("grid", "1")
	model.CreateAttr("gridSize", "10")
	model.CreateAttr("page", "1")
	model.CreateAttr("pageWidth", "1169")
	model.CreateAttr("pageHeight", "827")
	model.CreateAttr("background", "#ffffff")

	rootEl := model.CreateElement("root")
	cell0 := rootEl.CreateElement("mxCell")
	cell0.CreateAttr("id", "0")
	cell1 := rootEl.CreateElement("mxCell")
	cell1.CreateAttr("id", "1")
	cell1.CreateAttr("parent", "0")

	return &Page{diagram: diagram}
}

// RemovePage removes the page (diagram element) with the given id from the document.
// If no page with the given id exists, RemovePage is a no-op.
func (d *Document) RemovePage(id string) {
	root := d.tree.Root()
	if root == nil {
		return
	}
	for _, el := range root.SelectElements("diagram") {
		if el.SelectAttrValue("id", "") == id {
			root.RemoveChild(el)
			return
		}
	}
}

// ID returns the id attribute of the page's diagram element.
func (p *Page) ID() string {
	return p.diagram.SelectAttrValue("id", "")
}

// Name returns the name attribute of the page's diagram element.
func (p *Page) Name() string {
	return p.diagram.SelectAttrValue("name", "")
}

// Root returns the <root> element of the page for direct manipulation.
func (p *Page) Root() *etree.Element {
	model := p.diagram.FindElement("mxGraphModel")
	if model == nil {
		return nil
	}
	return model.FindElement("root")
}
