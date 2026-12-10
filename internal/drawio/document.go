// Package drawio handles reading and writing draw.io XML files.
package drawio

import (
	"bytes"
	"fmt"

	"github.com/beevik/etree"

	"github.com/docToolchain/Bausteinsicht/internal/model"
)

// Document represents a draw.io file (mxfile).
type Document struct {
	tree *etree.Document
}

// Page represents a single page (diagram element) within a Document.
type Page struct {
	diagram *etree.Element
}

// LoadDocument parses a draw.io XML file from disk.
// It validates the document structure to prevent data loss from corrupt files.
func LoadDocument(path string) (*Document, error) {
	tree := etree.NewDocument()
	if err := tree.ReadFromFile(path); err != nil {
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

	return &Document{tree: tree}, nil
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
	if _, err := doc.tree.WriteTo(&buf); err != nil {
		return fmt.Errorf("SaveDocument write: %w", err)
	}
	if err := model.WriteFileAtomic(path, ".drawio-tmp-*", drawioSelfClose(buf.Bytes())); err != nil {
		return fmt.Errorf("SaveDocument: %w", err)
	}
	return nil
}

// drawioSelfClose makes self-closing tags match draw.io's serializer, which
// writes "<tag ... />" with a space before the slash while beevik/etree writes
// "<tag .../>". Without this, every sync fights the editor over whitespace in
// git diffs.
//
// Inside element markup a literal "/>" can only be a tag close: etree escapes
// ">" as "&gt;" in attribute values and character data. The one place a raw
// "/>" may appear as content is a comment or CDATA section, whose bytes must be
// preserved verbatim, so those regions are copied through untouched.
func drawioSelfClose(b []byte) []byte {
	var out bytes.Buffer
	out.Grow(len(b) + 16)
	for i := 0; i < len(b); {
		if b[i] == '<' {
			if region := passthroughRegion(b[i:]); region > 0 {
				out.Write(b[i : i+region])
				i += region
				continue
			}
		}
		if b[i] == '/' && i+1 < len(b) && b[i+1] == '>' && (i == 0 || b[i-1] != ' ') {
			out.WriteString(" />")
			i += 2
			continue
		}
		out.WriteByte(b[i])
		i++
	}
	return out.Bytes()
}

// passthroughRegion returns the length of a leading comment or CDATA section in
// b (which starts at '<'), whose bytes must be copied verbatim, or 0 if b does
// not start with one.
func passthroughRegion(b []byte) int {
	for _, d := range []struct{ open, close string }{
		{"<!--", "-->"},
		{"<![CDATA[", "]]>"},
	} {
		if bytes.HasPrefix(b, []byte(d.open)) {
			if end := bytes.Index(b[len(d.open):], []byte(d.close)); end >= 0 {
				return len(d.open) + end + len(d.close)
			}
			return len(b) // unterminated: copy the rest verbatim
		}
	}
	return 0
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
